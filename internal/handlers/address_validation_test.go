package handlers

import (
	"math"
	"testing"
)

func TestAddressInputCoordinateValidation(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	cases := []struct {
		name    string
		input   addressInput
		wantErr bool
	}{
		{
			name: "valid pair",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Latitude:    ptr(-1.286389),
				Longitude:   ptr(36.817223),
			},
			wantErr: false,
		},
		{
			name: "empty coordinates",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
			},
			wantErr: false,
		},
		{
			name: "latitude only",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Latitude:    ptr(-1.286389),
			},
			wantErr: true,
		},
		{
			name: "longitude only",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Longitude:   ptr(36.817223),
			},
			wantErr: true,
		},
		{
			name: "nan latitude",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Latitude:    ptr(math.NaN()),
				Longitude:   ptr(36.817223),
			},
			wantErr: true,
		},
		{
			name: "inf longitude",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Latitude:    ptr(-1.286389),
				Longitude:   ptr(math.Inf(1)),
			},
			wantErr: true,
		},
		{
			name: "out of range latitude",
			input: addressInput{
				Label:       "Home",
				AddressLine: "Kimathi Street",
				City:        "Nairobi",
				Latitude:    ptr(95),
				Longitude:   ptr(36.817223),
			},
			wantErr: true,
		},
		{
			name: "clear coordinates with coordinates",
			input: addressInput{
				Label:            "Home",
				AddressLine:      "Kimathi Street",
				City:             "Nairobi",
				Latitude:         ptr(-1.286389),
				Longitude:        ptr(36.817223),
				ClearCoordinates: true,
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.input.validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("validate() error=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
