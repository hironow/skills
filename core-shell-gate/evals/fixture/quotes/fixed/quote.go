package fixed

import (
	"os"

	"example.com/billing/quotes/meter"
)

// Quote includes five setup units for a fixed-rate upload.
func Quote(payloadFile, rateFile string) (int, error) {
	payload, err := os.ReadFile(payloadFile)
	if err != nil {
		return 0, err
	}
	usage := meter.Measure(payload)
	units := usage.Units + 5
	rate, err := os.ReadFile(rateFile)
	if err != nil {
		return 0, err
	}
	return meter.Charge(units, rate)
}
