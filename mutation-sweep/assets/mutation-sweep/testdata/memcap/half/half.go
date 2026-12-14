// Package half uses more than half of a 64 MiB cap and less than all of it.
package half

// Keep holds what Fill allocated, so a GC cannot free it.
var Keep [][]byte

// Fill keeps n bytes in 1 MiB pieces.
func Fill(n int) {
	for total := 0; total < n; total += 1 << 20 {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		Keep = append(Keep, b)
	}
}
