package main

import (
	"database/sql/driver"
	"encoding/binary"
	"math"
	"modernc.org/sqlite"
)

// Both the stored vectors and the query vector are L2 normalized by embedding().
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("aether_cosine", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		a, ok := args[0].([]byte)
		b, ok2 := args[1].([]byte)
		if !ok || !ok2 || len(a) != len(b) || len(a)%4 != 0 {
			return nil, nil
		}
		sum := 0.
		for i := 0; i < len(a); i += 4 {
			av := math.Float32frombits(binary.LittleEndian.Uint32(a[i:]))
			bv := math.Float32frombits(binary.LittleEndian.Uint32(b[i:]))
			sum += float64(av) * float64(bv)
		}
		return sum, nil
	})
}
