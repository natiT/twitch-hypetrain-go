package server

import (
	"bytes"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/natiT/twitch-hypetrain-go/internal/config"
)

// pngSignature is the 8-byte PNG file header; enough for content sniffing to
// classify the upload as image/png.
var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// fileContent returns bytes that sniff as the given type: a PNG header for
// image/png, plain text for anything else.
func fileContent(contentType string) []byte {
	if contentType == "image/png" {
		return pngSignature
	}
	return []byte("plain text, not an image")
}

func multipartImage(t *testing.T, filename string, contentType string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="` + filename + `"`},
		"Content-Type":        {contentType},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, writeErr := part.Write(fileContent(contentType)); writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr := writer.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	return body, writer.FormDataContentType()
}

func uploadRequest(t *testing.T, slot string, filename string, contentType string) *http.Request {
	t.Helper()
	body, formContentType := multipartImage(t, filename, contentType)
	request := httptest.NewRequest("POST", "/upload/"+slot, body)
	request.Header.Set("Content-Type", formContentType)
	request.SetPathValue("slot", slot)
	return request
}

func TestUploadLeadStoresFileAndUpdatesState(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	app.handleUpload(recorder, uploadRequest(t, "lead", "loco.png", "image/png"))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if app.config.LeadImagePath == "" {
		t.Fatal("LeadImagePath not set")
	}
	if _, err := os.Stat(app.config.LeadImagePath); err != nil {
		t.Fatalf("stored file missing: %v", err)
	}
	if _, err := os.Stat(app.configPath); err != nil {
		t.Fatalf("config not saved: %v", err)
	}
	if app.state.LeadImage != "lead" {
		t.Fatalf("state.LeadImage = %q", app.state.LeadImage)
	}
}

func TestUploadBodySlotsBuildBodyList(t *testing.T) {
	app := newTestApp(t)

	app.handleUpload(httptest.NewRecorder(), uploadRequest(t, "body1", "a.png", "image/png"))
	app.handleUpload(httptest.NewRecorder(), uploadRequest(t, "body3", "c.png", "image/png"))

	var withImage []string
	for _, body := range app.state.Bodies {
		if body.HasImage {
			withImage = append(withImage, body.Slot)
		}
	}
	if got := strings.Join(withImage, ","); got != "body1,body3" {
		t.Fatalf("state.Bodies slots with an image = %q, want body1,body3", got)
	}
}

func TestDeleteMediaClearsSlot(t *testing.T) {
	app := newTestApp(t)
	app.handleUpload(httptest.NewRecorder(), uploadRequest(t, "body1", "a.png", "image/png"))
	storedPath := app.config.BodySlots[0].ImagePath

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("DELETE", "/media/body1", nil)
	request.SetPathValue("slot", "body1")
	app.handleDeleteMedia(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if app.config.BodySlots[0].ImagePath != "" {
		t.Fatalf("slot path not cleared: %q", app.config.BodySlots[0].ImagePath)
	}
	if app.state.Bodies[0].HasImage {
		t.Fatalf("body1 still flagged HasImage after delete: %+v", app.state.Bodies[0])
	}
	if _, err := os.Stat(storedPath); !os.IsNotExist(err) {
		t.Fatalf("file not removed: %v", err)
	}
}

func TestDeleteMediaRejectsUnknownSlot(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("DELETE", "/media/roof", nil)
	request.SetPathValue("slot", "roof")

	app.handleDeleteMedia(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}

func TestUploadRejectsUnknownSlot(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	app.handleUpload(recorder, uploadRequest(t, "roof", "x.png", "image/png"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}

func TestUploadRejectsNonImage(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	app.handleUpload(recorder, uploadRequest(t, "body1", "notes.txt", "text/plain"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}

func TestMediaReturns404WhenSlotEmpty(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/media/body2", nil)
	request.SetPathValue("slot", "body2")

	app.handleMedia(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", recorder.Code)
	}
}

// fullSpacingForm builds a POST body with every field handleSetOverlayConfig
// requires, applying overrides on top of sane defaults.
func fullSpacingForm(overrides map[string]string) string {
	values := url.Values{"leadOffsetY": {"0"}}
	for n := 1; n <= config.MaxBodyImages; n++ {
		values.Set(fmt.Sprintf("body%dGapX", n), "10")
		values.Set(fmt.Sprintf("body%dOffsetY", n), "0")
	}
	for key, value := range overrides {
		values.Set(key, value)
	}
	return values.Encode()
}

func TestOverlayConfigClampsSpacing(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	form := fullSpacingForm(map[string]string{
		"leadOffsetY":  "-9999",
		"body1GapX":    "9999",
		"body2OffsetY": "-9999",
	})
	request := httptest.NewRequest("POST", "/overlay-config", strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	app.handleSetOverlayConfig(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if app.config.LeadOffsetYPx != -200 || app.state.LeadOffsetY != -200 {
		t.Fatalf("leadOffsetY not clamped: %d", app.config.LeadOffsetYPx)
	}
	if app.config.BodySlots[0].GapXPx != 400 {
		t.Fatalf("body1 gapX not clamped: %d", app.config.BodySlots[0].GapXPx)
	}
	if app.config.BodySlots[1].OffsetYPx != -200 {
		t.Fatalf("body2 offsetY not clamped: %d", app.config.BodySlots[1].OffsetYPx)
	}
}

func TestOverlayConfigRejectsNonInteger(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()
	form := fullSpacingForm(map[string]string{"body3GapX": "wide"})
	request := httptest.NewRequest("POST", "/overlay-config", strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	app.handleSetOverlayConfig(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
}

func TestGetOverlayConfigReturnsStoredSpacing(t *testing.T) {
	app := newTestApp(t)
	app.config.LeadOffsetYPx = 15
	app.config.BodySlots[0].GapXPx = -30

	recorder := httptest.NewRecorder()
	app.handleGetOverlayConfig(recorder, httptest.NewRequest("GET", "/overlay-config", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"leadOffsetY":15`) || !strings.Contains(body, `"gapX":-30`) {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestUploadRejectsHTMLDisguisedAsImage(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	// An .html file: the bytes are text, so content sniffing rejects it.
	app.handleUpload(recorder, uploadRequest(t, "body1", "evil.html", "text/html"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", recorder.Code)
	}
	if app.config.BodySlots[0].ImagePath != "" {
		t.Fatalf("slot was set: %q", app.config.BodySlots[0].ImagePath)
	}
}

func TestUploadStoresExtensionFromContentNotFilename(t *testing.T) {
	app := newTestApp(t)
	recorder := httptest.NewRecorder()

	app.handleUpload(recorder, uploadRequest(t, "lead", "loco.html", "image/png"))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	if !strings.HasSuffix(app.config.LeadImagePath, "lead.png") {
		t.Fatalf("stored path %q, want a .png file", app.config.LeadImagePath)
	}
}

// failingReader delivers some bytes and then fails, like an upload whose
// connection drops halfway.
type failingReader struct{ sent bool }

func (reader *failingReader) Read(buffer []byte) (int, error) {
	if reader.sent {
		return 0, errors.New("connection dropped")
	}
	reader.sent = true
	return copy(buffer, "partial"), nil
}

func TestWriteToFileKeepsPreviousImageWhenCopyFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "lead.png")
	if err := os.WriteFile(target, []byte("previous image"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := writeToFile(target, &failingReader{}); err == nil {
		t.Fatal("expected an error for a dropped upload")
	}

	kept, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "previous image" {
		t.Errorf("target = %q, want the previous image untouched", kept)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}
