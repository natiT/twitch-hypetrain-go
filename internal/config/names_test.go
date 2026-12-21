package config

import "testing"

func TestDefaultNameLayoutSpreadsSeatsAboveTheCar(t *testing.T) {
	layout := DefaultNameLayout()

	if layout.FontSizePx != DefaultNameFontSize {
		t.Errorf("font size = %d, want %d", layout.FontSizePx, DefaultNameFontSize)
	}
	for index, seat := range layout.Seats {
		if seat.YPercent >= 0 {
			t.Errorf("seat %d y = %d, want above the car (< 0)", index, seat.YPercent)
		}
		if index > 0 && seat.XPercent <= layout.Seats[index-1].XPercent {
			t.Errorf("seat %d x = %d is not right of seat %d", index, seat.XPercent, index-1)
		}
	}
}

func TestNameLayoutNormalize(t *testing.T) {
	tests := []struct {
		name         string
		input        NameLayout
		wantFontSize int
		wantFirst    SeatPosition
	}{
		{
			name:         "empty layout from an older config",
			input:        NameLayout{},
			wantFontSize: DefaultNameFontSize,
			wantFirst:    defaultSeat(0),
		},
		{
			name:         "values far outside the limits",
			input:        NameLayout{FontSizePx: 500, Seats: []SeatPosition{{XPercent: -999, YPercent: 999}}},
			wantFontSize: NameFontSizeMax,
			wantFirst:    SeatPosition{XPercent: NameXPercentMin, YPercent: NameYPercentMax},
		},
		{
			name:         "font size below the minimum",
			input:        NameLayout{FontSizePx: 2},
			wantFontSize: NameFontSizeMin,
			wantFirst:    defaultSeat(0),
		},
		{
			name: "more seats than contributors per car",
			input: NameLayout{FontSizePx: 20, Seats: []SeatPosition{
				{XPercent: 10, YPercent: 10}, {XPercent: 20, YPercent: 20}, {XPercent: 30, YPercent: 30},
			}},
			wantFontSize: 20,
			wantFirst:    SeatPosition{XPercent: 10, YPercent: 10},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			layout := testCase.input
			layout.Normalize()

			if layout.FontSizePx != testCase.wantFontSize {
				t.Errorf("font size = %d, want %d", layout.FontSizePx, testCase.wantFontSize)
			}
			if len(layout.Seats) != DefaultContributorsPerCar {
				t.Fatalf("seats = %d, want %d", len(layout.Seats), DefaultContributorsPerCar)
			}
			if layout.Seats[0] != testCase.wantFirst {
				t.Errorf("first seat = %+v, want %+v", layout.Seats[0], testCase.wantFirst)
			}
		})
	}
}

func TestNormalizeEmoteSize(t *testing.T) {
	cases := map[int]int{0: DefaultEmoteSize, 2: EmoteSizeMin, 999: EmoteSizeMax, 64: 64}
	for input, want := range cases {
		layout := NameLayout{EmoteSizePx: input}
		layout.Normalize()
		if layout.EmoteSizePx != want {
			t.Errorf("emote size %d normalized to %d, want %d", input, layout.EmoteSizePx, want)
		}
	}
}
