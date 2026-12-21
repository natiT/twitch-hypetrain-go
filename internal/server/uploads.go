package server

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

const (
	gapXMin    = -200
	gapXMax    = 400
	offsetYMin = -200
	offsetYMax = 200

	dataDirPermissions os.FileMode = 0700
	maxUploadBytes                 = 10 << 20 // 10 MiB per image
	sniffLength                    = 512      // bytes http.DetectContentType looks at
)

// allowedImageExtensions maps the sniffed content type of an upload to the
// extension it is stored with. The extension never comes from the client's
// filename, so an upload cannot become an .html/.svg file that /media would
// serve as an active page.
var allowedImageExtensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var errNotAnImage = errors.New("file is not a PNG, JPEG, GIF or WebP image")

// slotImagePathLocked returns a pointer to the config image path for an upload
// slot ("lead" or "body1".."body10"), or nil for an unknown slot. BodySlots is
// always MaxBodyImages long (config.normalize), so no growth is needed. The
// caller must hold app.mutex.
func (app *appServer) slotImagePathLocked(slot string) *string {
	if slot == "lead" {
		return &app.config.LeadImagePath
	}
	index, ok := bodySlotIndex(slot)
	if !ok {
		return nil
	}
	return &app.config.BodySlots[index].ImagePath
}

// handleUpload serves POST /upload/{slot} (multipart form, field "file").
func (app *appServer) handleUpload(writer http.ResponseWriter, request *http.Request) {
	slot := request.PathValue("slot")
	if _, known := bodySlotIndex(slot); !known && slot != "lead" {
		http.Error(writer, "unknown slot: "+slot, http.StatusBadRequest)
		return
	}

	request.Body = http.MaxBytesReader(writer, request.Body, maxUploadBytes)
	file, _, formErr := request.FormFile("file")
	var tooLarge *http.MaxBytesError
	if errors.As(formErr, &tooLarge) {
		http.Error(writer, "file too large", http.StatusRequestEntityTooLarge)
		return
	}
	if formErr != nil {
		http.Error(writer, "missing file field: "+formErr.Error(), http.StatusBadRequest)
		return
	}
	defer closeAndLog(file, "uploaded file")

	extension, sniffErr := sniffImageExtension(file)
	if sniffErr != nil {
		http.Error(writer, sniffErr.Error(), http.StatusBadRequest)
		return
	}

	if mkdirErr := os.MkdirAll(app.dataDir, dataDirPermissions); mkdirErr != nil {
		http.Error(writer, "could not create data dir: "+mkdirErr.Error(), http.StatusInternalServerError)
		return
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	imagePath := app.slotImagePathLocked(slot)
	if imagePath == nil {
		http.Error(writer, "unknown slot: "+slot, http.StatusBadRequest)
		return
	}

	targetPath := filepath.Join(app.dataDir, slot+extension)
	if writeErr := writeToFile(targetPath, file); writeErr != nil {
		http.Error(writer, "could not save file: "+writeErr.Error(), http.StatusInternalServerError)
		return
	}
	if previousPath := *imagePath; previousPath != "" && previousPath != targetPath {
		removeImageFile(previousPath) // extension changed; drop the stale file
	}
	*imagePath = targetPath

	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}

// sniffImageExtension detects the image type from the file's content (not the
// client-supplied Content-Type or filename) and rewinds the file for copying.
func sniffImageExtension(file io.ReadSeeker) (string, error) {
	head := make([]byte, sniffLength)
	readCount, readErr := io.ReadFull(file, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return "", fmt.Errorf("reading upload: %w", readErr)
	}
	if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
		return "", fmt.Errorf("rewinding upload: %w", seekErr)
	}

	extension, allowed := allowedImageExtensions[http.DetectContentType(head[:readCount])]
	if !allowed {
		return "", errNotAnImage
	}
	return extension, nil
}

// writeToFile copies source to path without ever leaving a half-written file
// there: it writes a temp file next to it and renames it into place only after
// the copy and Close succeeded, so a failed upload keeps the previous image.
// The Close error counts, because a failed Close can mean the data never
// reached disk.
func writeToFile(path string, source io.Reader) error {
	temp, createErr := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if createErr != nil {
		return fmt.Errorf("creating temp file: %w", createErr)
	}
	tempPath := temp.Name()

	_, copyErr := io.Copy(temp, source)
	closeErr := temp.Close()
	if writeErr := errors.Join(copyErr, closeErr); writeErr != nil {
		removeImageFile(tempPath)
		return fmt.Errorf("writing %s: %w", tempPath, writeErr)
	}
	if renameErr := os.Rename(tempPath, path); renameErr != nil {
		removeImageFile(tempPath)
		return fmt.Errorf("moving upload into place: %w", renameErr)
	}
	return nil
}

// removeImageFile deletes an image that is no longer referenced. A file that
// is already gone is fine; any other failure is logged, since the request
// itself has succeeded and only a stray file is left behind.
func removeImageFile(path string) {
	removeErr := os.Remove(path)
	if removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
		log.Printf("could not remove image %s: %v", path, removeErr)
	}
}

func closeAndLog(closer io.Closer, description string) {
	if closeErr := closer.Close(); closeErr != nil {
		log.Printf("could not close %s: %v", description, closeErr)
	}
}

// handleDeleteMedia serves DELETE /media/{slot}: remove the file and clear the
// slot so the overlay falls back to a coloured rectangle.
func (app *appServer) handleDeleteMedia(writer http.ResponseWriter, request *http.Request) {
	slot := request.PathValue("slot")

	app.mutex.Lock()
	defer app.mutex.Unlock()

	imagePath := app.slotImagePathLocked(slot)
	if imagePath == nil {
		http.Error(writer, "unknown slot: "+slot, http.StatusBadRequest)
		return
	}
	if *imagePath != "" {
		removeImageFile(*imagePath)
		*imagePath = ""
	}

	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}

// handleMedia serves GET /media/{slot} with the uploaded image, or 404 when
// the slot is empty so the overlay's coloured-rectangle fallback takes over.
func (app *appServer) handleMedia(writer http.ResponseWriter, request *http.Request) {
	slot := request.PathValue("slot")

	app.mutex.Lock()
	var path string
	if imagePath := app.slotImagePathLocked(slot); imagePath != nil {
		path = *imagePath
	}
	app.mutex.Unlock()

	if path == "" {
		http.NotFound(writer, request)
		return
	}
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(writer, request, path)
}

// spacingConfig is the shape GET /overlay-config returns so the setup page can
// restore every slider on load.
type spacingConfig struct {
	BodyCount   int           `json:"bodyCount"`
	IdleMotion  bool          `json:"idleMotion"`
	MaxBodies   int           `json:"maxBodies"`
	LeadRiders  int           `json:"leadRiders"`
	LeadOffsetY int           `json:"leadOffsetY"`
	LeadNames   nameRender    `json:"leadNames"`
	Bodies      []bodySpacing `json:"bodies"`
}

type bodySpacing struct {
	GapX    int        `json:"gapX"`
	OffsetY int        `json:"offsetY"`
	Names   nameRender `json:"names"`
}

// handleGetOverlayConfig serves GET /overlay-config.
func (app *appServer) handleGetOverlayConfig(writer http.ResponseWriter, request *http.Request) {
	app.mutex.Lock()
	out := spacingConfig{
		BodyCount:   app.config.BodyCount,
		IdleMotion:  app.config.IdleMotion,
		MaxBodies:   config.MaxBodyImages,
		LeadRiders:  app.config.LeadRiders,
		LeadOffsetY: app.config.LeadOffsetYPx,
		LeadNames:   toNameRender(app.config.LeadNames),
	}
	for _, slot := range app.config.BodySlots {
		out.Bodies = append(out.Bodies, bodySpacing{
			GapX:    slot.GapXPx,
			OffsetY: slot.OffsetYPx,
			Names:   toNameRender(slot.Names),
		})
	}
	app.mutex.Unlock()

	writeJSON(writer, out)
}

// handleSetOverlayConfig serves POST /overlay-config. Fields: "leadOffsetY",
// and "body{N}GapX" / "body{N}OffsetY" for N in 1..MaxBodyImages. All may be
// negative.
func (app *appServer) handleSetOverlayConfig(writer http.ResponseWriter, request *http.Request) {
	leadOffsetY, leadErr := strconv.Atoi(request.FormValue("leadOffsetY"))
	if leadErr != nil {
		http.Error(writer, "leadOffsetY must be an integer", http.StatusBadRequest)
		return
	}

	gaps := make([]int, config.MaxBodyImages)
	offsets := make([]int, config.MaxBodyImages)
	for index := 0; index < config.MaxBodyImages; index++ {
		gapX, gapErr := strconv.Atoi(request.FormValue(fmt.Sprintf("body%dGapX", index+1)))
		offsetY, offsetErr := strconv.Atoi(request.FormValue(fmt.Sprintf("body%dOffsetY", index+1)))
		if gapErr != nil || offsetErr != nil {
			http.Error(writer, fmt.Sprintf("body%d gap/offset must be integers", index+1), http.StatusBadRequest)
			return
		}
		gaps[index] = clampInt(gapX, gapXMin, gapXMax)
		offsets[index] = clampInt(offsetY, offsetYMin, offsetYMax)
	}

	app.mutex.Lock()
	defer app.mutex.Unlock()

	app.config.LeadOffsetYPx = clampInt(leadOffsetY, offsetYMin, offsetYMax)
	for index := range app.config.BodySlots {
		app.config.BodySlots[index].GapXPx = gaps[index]
		app.config.BodySlots[index].OffsetYPx = offsets[index]
	}

	app.refreshLayoutLocked()

	if saveErr := config.Save(app.configPath, app.config); saveErr != nil {
		http.Error(writer, "could not save config: "+saveErr.Error(), http.StatusInternalServerError)
		return
	}
	app.broadcastLocked()
	writer.WriteHeader(http.StatusNoContent)
}
