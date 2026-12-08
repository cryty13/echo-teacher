package audio

import (
	"encoding/binary"
	"errors"
	"math"
)

// DecodeWAV reads a 16-bit PCM WAV (mono or stereo) and returns the samples
// as float32 in [-1, 1] (mono) and the sample rate.
func DecodeWAV(b []byte) ([]float32, int, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, errors.New("wav: não é um arquivo WAV")
	}
	var (
		rate, channels, bits int
		format               uint16
		data                 []byte
	)
	for p := 12; p+8 <= len(b); {
		id := string(b[p : p+4])
		size := int(binary.LittleEndian.Uint32(b[p+4 : p+8]))
		body := p + 8
		end := body + size
		if end > len(b) || size < 0 {
			end = len(b) // truncated file (e.g. an interrupted recording): use what is there
		}
		switch id {
		case "fmt ":
			if end-body < 16 {
				return nil, 0, errors.New("wav: bloco fmt inválido")
			}
			format = binary.LittleEndian.Uint16(b[body:])
			channels = int(binary.LittleEndian.Uint16(b[body+2:]))
			rate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
		case "data":
			data = b[body:end]
		}
		p = end + size%2 // chunks have an even size
		if id == "data" {
			break
		}
	}
	if rate == 0 || data == nil {
		return nil, 0, errors.New("wav: faltam os blocos fmt ou data")
	}
	if (format != 1 && format != 0xFFFE) || bits != 16 || channels < 1 {
		return nil, 0, errors.New("wav: só PCM de 16 bits é suportado")
	}

	frames := len(data) / (2 * channels)
	out := make([]float32, frames)
	for i := 0; i < frames; i++ {
		var sum float32
		for c := 0; c < channels; c++ {
			v := int16(binary.LittleEndian.Uint16(data[(i*channels+c)*2:]))
			sum += float32(v) / 32768
		}
		out[i] = sum / float32(channels)
	}
	return out, rate, nil
}

// FloatToPCM16 converts samples in [-1, 1] to 16-bit little-endian PCM.
func FloatToPCM16(samples []float32) []byte {
	out := make([]byte, 2*len(samples))
	for i, s := range samples {
		v := math.Max(-1, math.Min(1, float64(s)))
		binary.LittleEndian.PutUint16(out[2*i:], uint16(int16(v*32767)))
	}
	return out
}

// Resample changes the sample rate by linear interpolation (enough for
// voice: Whisper and the VAD work at 16 kHz).
func Resample(samples []float32, de, para int) []float32 {
	if de == para || de <= 0 || para <= 0 || len(samples) == 0 {
		return samples
	}
	n := int(int64(len(samples)) * int64(para) / int64(de))
	out := make([]float32, n)
	stepSize := float64(de) / float64(para)
	for i := range out {
		pos := float64(i) * stepSize
		j := int(pos)
		if j+1 >= len(samples) {
			out[i] = samples[len(samples)-1]
			continue
		}
		frac := float32(pos - float64(j))
		out[i] = samples[j]*(1-frac) + samples[j+1]*frac
	}
	return out
}
