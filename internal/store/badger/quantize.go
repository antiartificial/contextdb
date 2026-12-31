package badger

import "math"

// QuantizedVector stores a 4x memory-compressed int8 scalar quantization of a
// float32 embedding using symmetric absmax scaling.
type QuantizedVector struct {
	Data  []int8
	Scale float32
	Norm  float64
}

// QuantizeInt8 compresses a float32 embedding into int8 values in [-127, 127].
func QuantizeInt8(vec []float32) *QuantizedVector {
	if len(vec) == 0 {
		return &QuantizedVector{}
	}
	var maxAbs float32
	for _, v := range vec {
		a := v
		if a < 0 {
			a = -a
		}
		if a > maxAbs {
			maxAbs = a
		}
	}
	if maxAbs == 0 {
		return &QuantizedVector{Data: make([]int8, len(vec)), Scale: 1}
	}
	scale := maxAbs / 127.0
	invScale := 127.0 / maxAbs
	data := make([]int8, len(vec))
	var sumSq float64
	for i, v := range vec {
		q := math.Round(float64(v * invScale))
		if q > 127 {
			q = 127
		} else if q < -127 {
			q = -127
		}
		data[i] = int8(q)
		sumSq += q * q
	}
	return &QuantizedVector{
		Data:  data,
		Scale: scale,
		Norm:  math.Sqrt(sumSq),
	}
}

// Dequantize reconstructs an approximate float32 slice from q.
func (q *QuantizedVector) Dequantize() []float32 {
	if q == nil || len(q.Data) == 0 {
		return nil
	}
	out := make([]float32, len(q.Data))
	for i, b := range q.Data {
		out[i] = float32(b) * q.Scale
	}
	return out
}

// CosineWithFloat32 computes cosine similarity between q and a float32 query vector
// without allocating a dequantized slice.
func (q *QuantizedVector) CosineWithFloat32(query []float32) float64 {
	if q == nil || len(q.Data) == 0 || len(q.Data) != len(query) || q.Norm == 0 {
		return 0
	}
	var dot, qSq float64
	for i, b := range q.Data {
		qv := float64(query[i])
		dot += float64(b) * qv
		qSq += qv * qv
	}
	if qSq == 0 {
		return 0
	}
	return dot / (q.Norm * math.Sqrt(qSq))
}
