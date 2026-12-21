package config

// Name placement limits. Positions are percent of the car's box (0 = left/top
// edge, 100 = right/bottom edge); values outside 0..100 put a name beside or
// above the car.
const (
	NameXPercentMin = -25
	NameXPercentMax = 125
	NameYPercentMin = -50
	NameYPercentMax = 125

	NameFontSizeMin     = 10
	NameFontSizeMax     = 48
	DefaultNameFontSize = 18

	EmoteSizeMin     = 16
	EmoteSizeMax     = 128
	DefaultEmoteSize = 32

	defaultSeatYPercent = -12 // just above the car
)

// SeatPosition is where one passenger's name is centered on a car.
type SeatPosition struct {
	XPercent int `json:"x_percent"`
	YPercent int `json:"y_percent"`
}

// NameLayout is how passenger names are drawn on one car image: one seat per
// contributor riding that car, plus the font size and emote height in px at
// the overlay's car size.
type NameLayout struct {
	FontSizePx  int            `json:"font_size_px"`
	EmoteSizePx int            `json:"emote_size_px"`
	Seats       []SeatPosition `json:"seats"`
}

// DefaultNameLayout spreads the seats evenly side by side just above the car.
func DefaultNameLayout() NameLayout {
	seats := make([]SeatPosition, DefaultContributorsPerCar)
	for index := range seats {
		seats[index] = defaultSeat(index)
	}
	return NameLayout{FontSizePx: DefaultNameFontSize, EmoteSizePx: DefaultEmoteSize, Seats: seats}
}

func defaultSeat(index int) SeatPosition {
	const fullWidthPercent = 100
	spacing := fullWidthPercent / (DefaultContributorsPerCar + 1)
	return SeatPosition{XPercent: spacing * (index + 1), YPercent: defaultSeatYPercent}
}

// Normalize gives the layout exactly one seat per contributor and keeps every
// value inside its limits, so the overlay never has to guard against a
// hand-edited or older config file.
func (layout *NameLayout) Normalize() {
	for len(layout.Seats) < DefaultContributorsPerCar {
		layout.Seats = append(layout.Seats, defaultSeat(len(layout.Seats)))
	}
	layout.Seats = layout.Seats[:DefaultContributorsPerCar]

	if layout.FontSizePx == 0 {
		layout.FontSizePx = DefaultNameFontSize
	}
	layout.FontSizePx = clamp(layout.FontSizePx, NameFontSizeMin, NameFontSizeMax)
	if layout.EmoteSizePx == 0 {
		layout.EmoteSizePx = DefaultEmoteSize
	}
	layout.EmoteSizePx = clamp(layout.EmoteSizePx, EmoteSizeMin, EmoteSizeMax)
	for index := range layout.Seats {
		seat := &layout.Seats[index]
		seat.XPercent = clamp(seat.XPercent, NameXPercentMin, NameXPercentMax)
		seat.YPercent = clamp(seat.YPercent, NameYPercentMin, NameYPercentMax)
	}
}

func clamp(value int, low int, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
