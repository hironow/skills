// Package meter prices file uploads in started KiB.
package meter

import (
	"strconv"
	"strings"
)

type Usage struct {
	Units    int
	RateCard string
}

func Measure(payload []byte) Usage {
	units := len(payload) / 1024
	if len(payload)%1024 != 0 {
		units++
	}
	card := "standard"
	if units > 1 {
		card = "bulk"
	}
	return Usage{Units: units, RateCard: card}
}

func Charge(units int, rate []byte) (int, error) {
	cents, err := strconv.Atoi(strings.TrimSpace(string(rate)))
	if err != nil {
		return 0, err
	}
	return units * cents, nil
}
