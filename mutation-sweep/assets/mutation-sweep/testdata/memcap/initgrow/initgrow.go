// Package initgrow grows while its package variables are initialized, before
// any test or init function runs.
package initgrow

// Table is built at initialization.
var Table = grow(256 << 20)

func grow(limit int) [][]byte {
	var keep [][]byte
	for total := 0; total < limit; total += 1 << 20 {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		keep = append(keep, b)
	}
	return keep
}
