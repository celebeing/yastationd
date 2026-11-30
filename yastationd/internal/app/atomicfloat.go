package app

import (
	"math"
	"sync/atomic"
)

// atomicFloat is a float64 read and written from several goroutines (the light sensor's reading
// and the brightness that follows it: one goroutine measures, the render loop draws). The zero
// value is 0.
type atomicFloat struct{ bits atomic.Uint64 }

func (f *atomicFloat) Load() float64   { return math.Float64frombits(f.bits.Load()) }
func (f *atomicFloat) Store(v float64) { f.bits.Store(math.Float64bits(v)) }
