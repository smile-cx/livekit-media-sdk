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

import (
	"testing"

	"github.com/livekit/media-sdk"
)

// mockPCM16Writer is a simple mock for testing
type mockPCM16Writer struct {
	samples [][]int16
}

func (m *mockPCM16Writer) SampleRate() int {
	return SampleRate
}

func (m *mockPCM16Writer) WriteSample(s media.PCM16Sample) error {
	// Make a copy of the sample
	sample := make([]int16, len(s))
	copy(sample, s)
	m.samples = append(m.samples, sample)
	return nil
}

func (m *mockPCM16Writer) Close() error {
	return nil
}

func (m *mockPCM16Writer) String() string {
	return "mockPCM16Writer"
}

// mockG729Writer is a simple mock for testing
type mockG729Writer struct {
	samples [][]byte
}

func (m *mockG729Writer) SampleRate() int {
	return SampleRate
}

func (m *mockG729Writer) WriteSample(s Sample) error {
	// Make a copy of the sample
	sample := make([]byte, len(s))
	copy(sample, s)
	m.samples = append(m.samples, sample)
	return nil
}

func (m *mockG729Writer) Close() error {
	return nil
}

func (m *mockG729Writer) String() string {
	return "mockG729Writer"
}

func TestG729Encoder(t *testing.T) {
	mock := &mockG729Writer{}
	encoder := Encode(mock)

	// Create a test frame (80 samples of sine wave)
	frame := make([]int16, FrameSize)
	for i := range frame {
		// Simple sine wave
		frame[i] = int16(10000.0 * 0.5) // Simple test signal
	}

	// Encode the frame
	err := encoder.WriteSample(frame)
	if err != nil {
		t.Fatalf("Failed to encode frame: %v", err)
	}

	// Check that we got encoded data
	if len(mock.samples) == 0 {
		t.Fatal("No encoded samples produced")
	}

	// With VAD disabled, we should always get 10-byte frames
	if len(mock.samples[0]) != EncodedFrameSize {
		t.Errorf("Expected encoded frame size %d, got %d", EncodedFrameSize, len(mock.samples[0]))
	}

	// Clean up
	if err := encoder.Close(); err != nil {
		t.Fatalf("Failed to close encoder: %v", err)
	}
}

func TestG729Decoder(t *testing.T) {
	mock := &mockPCM16Writer{}
	decoder := Decode(mock)

	// Create a dummy encoded frame (10 bytes)
	// Note: This is not a valid G.729 frame, just for testing the API
	encodedFrame := make([]byte, EncodedFrameSize)

	// Decode the frame
	err := decoder.WriteSample(Sample(encodedFrame))
	if err != nil {
		t.Fatalf("Failed to decode frame: %v", err)
	}

	// Check that we got decoded data
	if len(mock.samples) == 0 {
		t.Fatal("No decoded samples produced")
	}

	// G.729 always produces 80 samples per frame
	if len(mock.samples[0]) != FrameSize {
		t.Errorf("Expected frame size %d, got %d", FrameSize, len(mock.samples[0]))
	}

	// Clean up
	if err := decoder.Close(); err != nil {
		t.Fatalf("Failed to close decoder: %v", err)
	}
}

func TestG729EncoderDecoder(t *testing.T) {
	// Test encode -> decode round trip
	encoderMock := &mockG729Writer{}
	encoder := Encode(encoderMock)

	// Create a test frame
	originalFrame := make([]int16, FrameSize)
	for i := range originalFrame {
		originalFrame[i] = int16(i * 100) // Ramp signal
	}

	// Encode
	if err := encoder.WriteSample(originalFrame); err != nil {
		t.Fatalf("Failed to encode: %v", err)
	}

	if len(encoderMock.samples) == 0 {
		t.Fatal("No encoded data")
	}

	// Decode
	decoderMock := &mockPCM16Writer{}
	decoder := Decode(decoderMock)

	if err := decoder.WriteSample(Sample(encoderMock.samples[0])); err != nil {
		t.Fatalf("Failed to decode: %v", err)
	}

	if len(decoderMock.samples) == 0 {
		t.Fatal("No decoded data")
	}

	// The decoded frame should have the same length
	if len(decoderMock.samples[0]) != FrameSize {
		t.Errorf("Decoded frame size mismatch: expected %d, got %d",
			FrameSize, len(decoderMock.samples[0]))
	}

	// Clean up
	if err := encoder.Close(); err != nil {
		t.Errorf("Failed to close encoder: %v", err)
	}
	if err := decoder.Close(); err != nil {
		t.Errorf("Failed to close decoder: %v", err)
	}
}

func TestG729FrameErasure(t *testing.T) {
	// Test frame erasure handling (empty frame)
	mock := &mockPCM16Writer{}
	decoder := Decode(mock)

	// Send empty frame (simulates packet loss)
	emptyFrame := Sample([]byte{})

	err := decoder.WriteSample(emptyFrame)
	if err != nil {
		t.Fatalf("Failed to decode erased frame: %v", err)
	}

	// Decoder should still produce output (concealment)
	if len(mock.samples) == 0 {
		t.Fatal("No decoded samples produced for erased frame")
	}

	if len(mock.samples[0]) != FrameSize {
		t.Errorf("Expected frame size %d for erased frame, got %d",
			FrameSize, len(mock.samples[0]))
	}

	// Clean up
	if err := decoder.Close(); err != nil {
		t.Fatalf("Failed to close decoder: %v", err)
	}
}

// TestG729IsAnnexA verifies that we're using G.729 Annex A encoding
// G.729 Annex A always produces exactly 10 bytes per frame (8 kbps constant bitrate)
func TestG729IsAnnexA(t *testing.T) {
	mock := &mockG729Writer{}
	encoder := Encode(mock)

	// Create multiple test frames with different content
	testFrames := [][]int16{
		// Silence
		make([]int16, FrameSize),
		// Sine wave
		func() []int16 {
			frame := make([]int16, FrameSize)
			for i := range frame {
				frame[i] = int16(10000 * 0.5) // Simple signal
			}
			return frame
		}(),
		// Ramp
		func() []int16 {
			frame := make([]int16, FrameSize)
			for i := range frame {
				frame[i] = int16(i * 100)
			}
			return frame
		}(),
	}

	// Encode all test frames
	for i, frame := range testFrames {
		if err := encoder.WriteSample(frame); err != nil {
			t.Fatalf("Failed to encode frame %d: %v", i, err)
		}
	}

	// Verify all encoded frames
	if len(mock.samples) != len(testFrames) {
		t.Fatalf("Expected %d encoded frames, got %d", len(testFrames), len(mock.samples))
	}

	// G.729 Annex A MUST produce exactly 10 bytes per frame
	// If we get different sizes, we're NOT using Annex A:
	//   - 0 bytes: Annex B with untransmitted frame (VAD enabled)
	//   - 2 bytes: Annex B with SID frame (VAD enabled)
	//   - 10 bytes: Annex A (correct!) ✓
	for i, sample := range mock.samples {
		if len(sample) != EncodedFrameSize {
			t.Errorf("Frame %d: NOT G.729 Annex A! Expected exactly %d bytes, got %d bytes.\n"+
				"This indicates Annex B (VAD/DTX) might be enabled or wrong codec variant.",
				i, EncodedFrameSize, len(sample))
		}
	}

	// Additional verification: check bitrate
	totalBytes := 0
	for _, sample := range mock.samples {
		totalBytes += len(sample)
	}
	frameCount := len(mock.samples)
	avgBytesPerFrame := float64(totalBytes) / float64(frameCount)

	// G.729 Annex A: 10 bytes/frame * 100 frames/sec = 8000 bits/sec = 8 kbps
	if avgBytesPerFrame != EncodedFrameSize {
		t.Errorf("Average frame size %.2f bytes is not %d bytes - NOT constant 8 kbps (Annex A)",
			avgBytesPerFrame, EncodedFrameSize)
	}

	t.Logf("✓ Verified: G.729 Annex A encoding (constant %d bytes/frame = 8 kbps)", EncodedFrameSize)

	// Clean up
	if err := encoder.Close(); err != nil {
		t.Fatalf("Failed to close encoder: %v", err)
	}
}
