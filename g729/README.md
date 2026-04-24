# G.729 Codec Support for LiveKit

This package provides G.729 Annex A/B codec support for LiveKit using the [bcg729](https://gitlab.linphone.org/BC/public/bcg729) library.

## Features

- Full G.729 Annex A/B encoder and decoder
- 8 kbps bitrate (10 bytes per 10ms frame)
- 8 kHz sample rate
- Optional VAD/DTX support for bandwidth optimization
- Patent-free (all G.729 patents expired in November 2016)

## Prerequisites

### macOS
```bash
brew install cmake
```

### Linux (Debian/Ubuntu)
```bash
sudo apt-get install cmake build-essential
```

### Linux (RHEL/Fedora)
```bash
sudo yum install cmake gcc gcc-c++ make
```

## Building bcg729

Before building the LiveKit SIP project with G.729 support, you need to compile the bcg729 library:

```bash
cd bcg729
cmake . -DCMAKE_BUILD_TYPE=Release -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DENABLE_TESTS=YES
make
```

This will create the static library at `bcg729/src/libbcg729.a` which is automatically linked by the Go build process.

### Build Options

To enable unit tests:
```bash
cmake .. -DENABLE_TESTS=YES
make check
```

## Usage

The codec is automatically registered when the package is imported. Simply import the media codec package in your SIP application:

```go
import (
    _ "github.com/livekit/media-sdk/g729"
)
```

## Configuration

### VAD/DTX (Voice Activity Detection / Discontinuous Transmission)

By default, VAD/DTX is disabled. To enable it, modify the encoder initialization in `g729.go`:

```go
// Change from:
ctx := C.initBcg729EncoderChannel(0)

// To:
ctx := C.initBcg729EncoderChannel(1)
```

When enabled, the encoder will output:
- 10 bytes for voice frames
- 2 bytes for SID (Silence Insertion Descriptor) frames
- 0 bytes for untransmitted frames

### Debug Logging

Set the environment variable LK_DUMP_G729 to dump encoded/decoded frames to files:

```bash
export LK_DUMP_G729=true
```

This will create files like:
- `sip_g729_enc_<id>_in.pcm` - PCM input to encoder
- `sip_g729_enc_<id>_out.g729` - Encoded output
- `sip_g729_dec_<id>_in.g729` - Encoded input to decoder
- `sip_g729_dec_<id>_out.pcm` - PCM output from decoder

Set the environment variable LK_LOG_G729 to log in livekit sip error and frames received for debugging purposes:

```bash
export LK_LOG_G729=true
```

## Technical Details

### Frame Format
- Frame duration: 10ms
- Samples per frame: 80 (at 8 kHz)
- Encoded frame size: 10 bytes (8 kbps)
- Sample format: 16-bit signed PCM

### SDP Parameters
- Codec name: `G729`
- RTP payload type: 18 (static)
- RTP clock rate: 8000 Hz

### Priority
- Default codec priority (-30) is below the G711 codec (-20)
- Set the environment variable LK_PRIORITY_G729 to customize it

### Limitations
- Only 8 kHz sample rate is supported (G.729 specification)
- Mono audio only (single channel)
- Frame size must be exactly 80 samples

## License

- bcg729: Dual licensed under GPLv3 or proprietary license
- This integration code: Apache License 2.0

## References

- [ITU-T G.729](https://www.itu.int/rec/T-REC-G.729)
- [bcg729 Library](https://gitlab.linphone.org/BC/public/bcg729)
- [RFC 3551 - RTP Profile for Audio and Video Conferences](https://www.rfc-editor.org/rfc/rfc3551)
