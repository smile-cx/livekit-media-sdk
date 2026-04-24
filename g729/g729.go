// Copyright 2024 LiveKit, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// 	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package g729

/*
#cgo darwin CFLAGS: -I/opt/homebrew/include
#cgo darwin LDFLAGS: -L/opt/homebrew/lib

#cgo linux LDFLAGS: -lbcg729
#cgo darwin LDFLAGS: -lbcg729

#include <bcg729/encoder.h>
#include <bcg729/decoder.h>
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"sync/atomic"
	"unsafe"

	prtp "github.com/pion/rtp"

	"github.com/livekit/media-sdk"
	"github.com/livekit/media-sdk/rtp"
)

const (
	SDPName = "G729/8000"
	// G.729 Annex A frame size
	FrameSize        = 80  // 10ms @ 8kHz
	EncodedFrameSize = 10  // 10 bytes per frame (8 kbps)
	SampleRate       = 8000
)

var (
	g729ID        atomic.Uint32
	dumpToFile    = os.Getenv("LK_DUMP_G729") == "true"
	enableLogging = os.Getenv("LK_LOG_G729") == "true"
)

func getEnvAsInt(key string, fallback int) int {
	valueStr, exists := os.LookupEnv(key)
	
	if !exists || valueStr == "" {
		return fallback
	}

	valueInt, err := strconv.Atoi(valueStr)
	if err != nil {
		return fallback
	}

	return valueInt
}

func init() {
	// Register G.729 Annex A codec
	// Note: bcg729 library always implements G.729 Annex A (reduced complexity variant)
	// The enableVAD parameter only controls Annex B (VAD/DTX), not the base algorithm
	// Default priority is below the G711 codec (-20)
	media.RegisterCodec(rtp.NewAudioCodec(media.CodecInfo{
		SDPName:      SDPName,
		SampleRate:   SampleRate,
		RTPClockRate: SampleRate,
		RTPDefType:   prtp.PayloadTypeG729,
		RTPIsStatic:  true,
		Priority:     getEnvAsInt("LK_PRIORITY_G729", -30),
		FileExt:      "g729",
	}, Decode, Encode))
}

type Sample []byte

func (s Sample) Size() int {
	return len(s)
}

func (s Sample) CopyTo(dst []byte) (int, error) {
	if len(dst) < len(s) {
		return 0, io.ErrShortBuffer
	}
	n := copy(dst, s)
	return n, nil
}

type Writer = media.WriteCloser[Sample]

// Decoder decodes G.729 to PCM16
type Decoder struct {
	ctx         *C.bcg729DecoderChannelContextStruct
	buf         media.PCM16Sample
	w           media.PCM16Writer
	frameCount  int64 // Track frames decoded for logging
	packetCount int64 // Track RTP packets received
}

func (d *Decoder) String() string {
	return fmt.Sprintf("G729(decode) -> %s", d.w)
}

func (d *Decoder) SampleRate() int {
	return d.w.SampleRate()
}

func (d *Decoder) Close() error {
	if d.ctx != nil {
		C.closeBcg729DecoderChannel(d.ctx)
		d.ctx = nil
	}
	return d.w.Close()
}

func (d *Decoder) WriteSample(in Sample) error {
	// Ensure buffer is large enough
	if cap(d.buf) < FrameSize {
		d.buf = make([]int16, FrameSize)
	}
	d.buf = d.buf[:FrameSize]

	// Track packet count
	d.packetCount++

	// Validate payload size
	// Standard: 20 bytes (2 frames, 20ms)
	// Non-standard: 10 bytes (1 frame, 10ms)
	// Frame erasure: 0 bytes (packet loss)
	if len(in) != 0 && len(in) != EncodedFrameSize && len(in) != EncodedFrameSize*2 {
		err := fmt.Errorf("g729: invalid payload size: got %d, expected 0, %d, or %d",
			len(in), EncodedFrameSize, EncodedFrameSize*2)
		if enableLogging {
			log.Printf("[G729 Decoder] ERROR: %v (packet #%d)", err, d.packetCount)
		}
		return err
	}

	// Process each 10-byte frame in the payload
	// Standard RTP packets contain 2 frames (20 bytes)
	framesInPacket := 0
	for offset := 0; offset < len(in); offset += EncodedFrameSize {
		frameErased := uint8(0)
		sidFrame := uint8(0)
		var bitStream *C.uint8_t
		bitStreamLen := C.uint8_t(0)

		if len(in) == 0 {
			// Frame erasure (packet loss concealment)
			frameErased = 1
			bitStream = nil
			bitStreamLen = 0
			if enableLogging {
				log.Printf("[G729 Decoder] Frame erasure (packet loss) for packet #%d", d.packetCount)
			}
		} else {
			// Extract single 10-byte frame
			frame := in[offset : offset+EncodedFrameSize]
			bitStream = (*C.uint8_t)(unsafe.Pointer(&frame[0]))
			bitStreamLen = C.uint8_t(EncodedFrameSize)
		}

		// Decode the frame (10 bytes → 80 samples @ 8kHz)
		C.bcg729Decoder(
			d.ctx,
			bitStream,
			bitStreamLen,
			C.uint8_t(frameErased),
			C.uint8_t(sidFrame),
			0, // rfc3389PayloadFlag
			(*C.int16_t)(unsafe.Pointer(&d.buf[0])),
		)

		// Track frame count
		d.frameCount++
		framesInPacket++

		// Write decoded PCM samples to resampler/writer
		if err := d.w.WriteSample(d.buf); err != nil {
			return err
		}

		// Handle frame erasure (0-byte payload) - only decode once
		if len(in) == 0 {
			break
		}
	}

	// Log progress periodically (every 100 packets = ~2 seconds at 50 pkt/sec)
	if enableLogging && d.packetCount%100 == 0 {
		log.Printf("[G729 Decoder] Processed %d packets, %d frames total", d.packetCount, d.frameCount)
	}

	return nil
}

func Decode(w media.PCM16Writer) (w2 Writer) {
	// G.729 is always 8kHz, resample if needed
	if w.SampleRate() != SampleRate {
		w = media.ResampleWriter(w, SampleRate)
	}

	if dumpToFile {
		id := g729ID.Add(1)
		pref := fmt.Sprintf("sip_g729_dec_%d", id)
		w = media.DumpWriterPCM16(pref+"_out", w)
		defer func() {
			w2 = media.DumpWriter[Sample]("g729", pref+"_in", w2)
		}()
	}

	ctx := C.initBcg729DecoderChannel()
	if enableLogging {
		log.Printf("[G729 Decoder] Initialized (target sample rate: %d Hz)", w.SampleRate())
	}
	return &Decoder{
		w:   w,
		ctx: ctx,
		buf: make([]int16, FrameSize),
	}
}

// Encoder encodes PCM16 to G.729
type Encoder struct {
	ctx         *C.bcg729EncoderChannelContextStruct
	buf         Sample
	accum       []byte // Accumulator for 2 frames (20 bytes) before RTP emission
	w           Writer
	frameCount  int64 // Track frames encoded
	packetCount int64 // Track RTP packets emitted
}

func (e *Encoder) String() string {
	return fmt.Sprintf("G729(encode) -> %s", e.w)
}

func (e *Encoder) SampleRate() int {
	return SampleRate
}

func (e *Encoder) Close() error {
	// Warn if partial frame is buffered (should not happen in normal operation)
	if len(e.accum) > 0 {
		msg := fmt.Sprintf("g729: warning: discarding %d partial bytes on encoder close (encoded %d frames, emitted %d packets)",
			len(e.accum), e.frameCount, e.packetCount)
		fmt.Fprintln(os.Stderr, msg)
		if enableLogging {
			log.Print("[G729 Encoder] " + msg)
		}
	} else if enableLogging {
		log.Printf("[G729 Encoder] Closed cleanly (encoded %d frames, emitted %d packets)", e.frameCount, e.packetCount)
	}

	if e.ctx != nil {
		C.closeBcg729EncoderChannel(e.ctx)
		e.ctx = nil
	}
	return e.w.Close()
}

func (e *Encoder) WriteSample(in media.PCM16Sample) error {
	// G.729 requires 80 samples per frame, but accept multiples for flexibility
	// LiveKit often sends 160 samples (20ms @ 8kHz), which is 2 frames
	if len(in)%FrameSize != 0 {
		err := fmt.Errorf("g729: invalid frame size: got %d, expected multiple of %d", len(in), FrameSize)
		if enableLogging {
			log.Printf("[G729 Encoder] ERROR: %v", err)
		}
		return err
	}

	// Ensure output buffer is large enough
	if cap(e.buf) < EncodedFrameSize {
		e.buf = make(Sample, EncodedFrameSize)
	}
	e.buf = e.buf[:EncodedFrameSize]

	// Process input in 80-sample chunks (10ms frames)
	for offset := 0; offset < len(in); offset += FrameSize {
		chunk := in[offset : offset+FrameSize]

		var bitStreamLen C.uint8_t

		// Encode the frame (80 samples → 10 bytes)
		C.bcg729Encoder(
			e.ctx,
			(*C.int16_t)(unsafe.Pointer(&chunk[0])),
			(*C.uint8_t)(unsafe.Pointer(&e.buf[0])),
			&bitStreamLen,
		)

		// Track frame count
		e.frameCount++

		// Accumulate encoded frame
		// Standard G.729 RTP packetization uses 20ms packets (2 frames, 20 bytes)
		e.accum = append(e.accum, e.buf[:bitStreamLen]...)

		// Emit RTP packet when we have accumulated 2 frames (20 bytes)
		if len(e.accum) >= EncodedFrameSize*2 {
			packet := e.accum[:EncodedFrameSize*2]
			err := e.w.WriteSample(packet)
			e.accum = e.accum[EncodedFrameSize*2:] // Remove sent frames
			if err != nil {
				return err
			}
			e.packetCount++

			// Log progress periodically (every 100 packets = ~2 seconds at 50 pkt/sec)
			if enableLogging && e.packetCount%100 == 0 {
				log.Printf("[G729 Encoder] Emitted %d packets (%d frames encoded)", e.packetCount, e.frameCount)
			}
		}
	}

	return nil
}

func Encode(w Writer) (w2 media.PCM16Writer) {
	// Validate sample rate
	if w.SampleRate() != SampleRate {
		panic(fmt.Sprintf("g729: unsupported sample rate: %d (expected %d)", w.SampleRate(), SampleRate))
	}

	if dumpToFile {
		id := g729ID.Add(1)
		pref := fmt.Sprintf("sip_g729_enc_%d", id)
		w = media.DumpWriter[Sample]("g729", pref+"_out", w)
		defer func() {
			w2 = media.DumpWriterPCM16(pref+"_in", w2)
		}()
	}

	// Initialize G.729 Annex A encoder
	//
	// Important: bcg729 ALWAYS uses G.729 Annex A algorithm (reduced complexity CS-ACELP)
	// This cannot be changed - it's the core implementation.
	//
	// The enableVAD parameter (0 or 1) only controls G.729 Annex B features:
	//   enableVAD = 0: Pure G.729 Annex A (always 10 bytes/frame at 8 kbps)
	//   enableVAD = 1: G.729 Annex A + Annex B (VAD/DTX: 0, 2, or 10 bytes/frame)
	//
	// Currently using VAD disabled for consistent 8 kbps encoding
	ctx := C.initBcg729EncoderChannel(0)

	if enableLogging {
		log.Printf("[G729 Encoder] Initialized (input sample rate: 8000 Hz, VAD: disabled)")
	}

	return &Encoder{
		w:     w,
		ctx:   ctx,
		buf:   make(Sample, EncodedFrameSize),
		accum: make([]byte, 0, EncodedFrameSize*2), // Pre-allocate for 2 frames
	}
}
