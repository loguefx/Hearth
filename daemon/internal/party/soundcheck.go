package party

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// SoundCheck is the sound check's audio: a short click every second (a higher one every
// fourth second) for ten minutes, as a WAV file made on the fly. Every TV in the party plays
// it in step; when two rooms' clicks sound like one, their sound delays are right.
type SoundCheck struct{ off int64 }

const (
	scRate    = 48000
	scSeconds = 600
	scHeader  = 44
	scData    = scRate * scSeconds * 2 // 16-bit mono
	scClick   = scRate * 4 / 1000      // 4 ms
)

func NewSoundCheck() *SoundCheck { return &SoundCheck{} }

// Size of the whole file.
func (s *SoundCheck) Size() int64 { return scHeader + scData }

func (s *SoundCheck) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += s.off
	case io.SeekEnd:
		offset += s.Size()
	}
	if offset < 0 {
		return 0, errors.New("negative position")
	}
	s.off = offset
	return offset, nil
}

func (s *SoundCheck) Read(p []byte) (int, error) {
	if s.off >= s.Size() {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && s.off < s.Size() {
		p[n] = s.byteAt(s.off)
		n++
		s.off++
	}
	return n, nil
}

func (s *SoundCheck) byteAt(off int64) byte {
	if off < scHeader {
		return header()[off]
	}
	i := (off - scHeader) / 2 // sample number
	v := uint16(int16(sample(i)))
	if (off-scHeader)%2 == 0 {
		return byte(v)
	}
	return byte(v >> 8)
}

// sample i: silence, except a 4 ms tone burst at the start of every second.
func sample(i int64) float64 {
	in := i % scRate
	if in >= scClick {
		return 0
	}
	freq := 2000.0
	if (i/scRate)%4 == 0 {
		freq = 3000
	}
	t := float64(in) / scRate
	env := math.Sin(math.Pi * float64(in) / scClick) // smooth in and out: no pop
	return 26000 * env * math.Sin(2*math.Pi*freq*t)
}

var wavHeader = makeHeader()

func header() []byte { return wavHeader }

func makeHeader() []byte {
	h := make([]byte, scHeader)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+scData))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 1) // mono
	binary.LittleEndian.PutUint32(h[24:], scRate)
	binary.LittleEndian.PutUint32(h[28:], scRate*2)
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], scData)
	return h
}
