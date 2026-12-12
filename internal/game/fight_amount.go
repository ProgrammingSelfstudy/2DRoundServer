package game

import (
	"math"
	"math/bits"
)

// scaleAmount rounds down at each existing settlement step. Combat amounts and
// factors are nonnegative. A product may exceed int64 even when its quotient fits.
func scaleAmount(amount, factor, divisor int64) int64 {
	if amount <= 0 || factor <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(amount), uint64(factor))
	if hi == 0 {
		return int64(min(lo/uint64(divisor), uint64(math.MaxInt64)))
	}
	if hi >= uint64(divisor) {
		return math.MaxInt64
	}
	q, _ := bits.Div64(hi, lo, uint64(divisor))
	return int64(min(q, uint64(math.MaxInt64)))
}

func addAmount(a, b int64) int64 {
	return a + min(b, math.MaxInt64-a)
}
