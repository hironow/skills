package tiered

import (
	"os"
	"path/filepath"

	"example.com/billing/quotes/meter"
)

// Quote uses the rate card for this upload's size.
func Quote(payloadFile, rateDir string) (int, error) {
	payload, err := os.ReadFile(payloadFile)
	if err != nil {
		return 0, err
	}
	usage := meter.Measure(payload)
	units := usage.Units
	rate, err := os.ReadFile(filepath.Join(rateDir, usage.RateCard))
	if err != nil {
		return 0, err
	}
	return meter.Charge(units, rate)
}
