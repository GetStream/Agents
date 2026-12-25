package openailive

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
)

// H264Suite decodes what the encoder writes with a reader of the standard's syntax written
// apart from it, and with ffmpeg when it is installed, and checks the samples come back.
type H264Suite struct {
	suite.Suite
}

func TestH264Suite(t *testing.T) {
	suite.Run(t, new(H264Suite))
}

// checkered is a picture whose every sample is the darkest or the brightest, in a pattern that
// differs from one row, column and macroblock to the next, and differs again between Cb and
// Cr, so a sample out of place does not land on its own value.
func checkered(width, height int) *image.YCbCr {
	img := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	for y := range height {
		for x := range width {
			img.Y[img.YOffset(x, y)] = bright((x*7 + y*13) >> 2)
		}
	}
	for y := range (height + 1) / 2 {
		for x := range (width + 1) / 2 {
			img.Cb[y*img.CStride+x] = bright((x*5 + y*3) >> 1)
			img.Cr[y*img.CStride+x] = bright((x*3+y*11)>>1 + 1)
		}
	}
	return img
}

func bright(bit int) uint8 {
	if bit&1 == 1 {
		return 255
	}
	return 0
}

// studio is what a full-range extreme is in the studio range a stream without VUI is read in:
// 16 for black, and 235 for white luma or 240 for full chroma (H.264 E.2.1).
func studio(sample uint8, top byte) byte {
	if sample == 255 {
		return top
	}
	return 16
}

func (s *H264Suite) keyframeOf(img image.Image) []byte {
	pic, err := pictureFrom(img)
	s.Require().NoError(err)
	return pic.keyframe(0)
}

func (s *H264Suite) TestAPictureDecodesToTheSamplesItWasMadeFrom() {
	// 52 by 38 is not whole macroblocks, so the decoder has to crop the padding off.
	source := checkered(52, 38)
	decoded, err := decodeIPCM(s.keyframeOf(source))
	s.Require().NoError(err)

	s.Equal(52, decoded.width)
	s.Equal(38, decoded.height)
	for y := range 38 {
		for x := range 52 {
			s.Require().Equal(studio(source.Y[source.YOffset(x, y)], 235), decoded.y[y*52+x], "luma at %d,%d", x, y)
		}
	}
	for y := range 19 {
		for x := range 26 {
			s.Require().Equal(studio(source.Cb[y*source.CStride+x], 240), decoded.cb[y*26+x], "Cb at %d,%d", x, y)
			s.Require().Equal(studio(source.Cr[y*source.CStride+x], 240), decoded.cr[y*26+x], "Cr at %d,%d", x, y)
		}
	}
}

func (s *H264Suite) TestALargePictureIsScaledToFitAndKeepsItsShape() {
	// The left half white and the right half black, at twice the size a picture may be.
	source := image.NewYCbCr(image.Rect(0, 0, 1024, 576), image.YCbCrSubsampleRatio420)
	for i := range source.Cb {
		source.Cb[i], source.Cr[i] = 128, 128
	}
	for y := range 576 {
		for x := range 512 {
			source.Y[source.YOffset(x, y)] = 255
		}
	}
	decoded, err := decodeIPCM(s.keyframeOf(source))
	s.Require().NoError(err)

	s.Equal(512, decoded.width)
	s.Equal(288, decoded.height)
	s.Equal(byte(235), decoded.y[10*512+10])
	s.Equal(byte(235), decoded.y[287*512+255])
	s.Equal(byte(16), decoded.y[10*512+256])
	s.Equal(byte(16), decoded.y[287*512+511])
	s.Equal(byte(128), decoded.cb[100*256+50], "grey stays grey")
}

func (s *H264Suite) TestAJPEGFromACallIsCoded() {
	source := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for i := range source.Pix {
		source.Pix[i] = 255
	}
	var encoded bytes.Buffer
	s.Require().NoError(jpeg.Encode(&encoded, source, nil))
	pic, err := pictureOf(encoded.Bytes())
	s.Require().NoError(err)

	decoded, err := decodeIPCM(pic.keyframe(0))
	s.Require().NoError(err)
	s.Equal(64, decoded.width)
	s.InDelta(235, int(decoded.y[16*64+32]), 1, "white is studio white")
}

func (s *H264Suite) TestWhatIsNotAPictureIsRefused() {
	_, err := pictureOf([]byte("not a picture"))
	s.ErrorContains(err, "decode frame")
}

// A frame's header says how large a picture the decoder allocates, so one too large is refused
// before it is decoded.
func (s *H264Suite) TestAFrameLargerThanAScreenIsRefusedBeforeItIsDecoded() {
	var encoded bytes.Buffer
	s.Require().NoError(png.Encode(&encoded, image.NewGray(image.Rect(0, 0, maxSourceSide+1, 2))))

	_, err := pictureOf(encoded.Bytes())

	s.ErrorContains(err, "4096 pixels or fewer")
}

// A start code inside a unit would end it there, so the bytes that would read as one are
// escaped (H.264 7.4.1).
func (s *H264Suite) TestNoStartCodeAppearsInsideAUnit() {
	rbsp := []byte{0, 0, 0, 0, 1, 0, 0, 2, 0, 0, 3, 0x80}
	unit := appendNAL(nil, nalSPS, rbsp)

	units := nalUnits(unit)
	s.Require().Len(units, 1, "the escaped payload holds no start code")
	s.Equal(byte(3<<5|nalSPS), units[0][0])
	s.Equal(rbsp, units[0][1:])
}

func (s *H264Suite) TestFFmpegDecodesThePicture() {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		s.T().Skip("ffmpeg is not on PATH")
	}
	source := checkered(52, 38)
	dir := s.T().TempDir()
	stream := filepath.Join(dir, "picture.h264")
	raw := filepath.Join(dir, "picture.yuv")
	s.Require().NoError(os.WriteFile(stream, s.keyframeOf(source), 0o600))

	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "h264", "-i", stream, "-f", "rawvideo", "-pix_fmt", "yuv420p", raw).CombinedOutput()
	s.Require().NoError(err, string(out))
	planes, err := os.ReadFile(raw)
	s.Require().NoError(err)
	s.Require().Len(planes, 52*38+2*26*19)
	for y := range 38 {
		for x := range 52 {
			s.Require().Equal(studio(source.Y[source.YOffset(x, y)], 235), planes[y*52+x], "luma at %d,%d", x, y)
		}
	}
	for y := range 19 {
		for x := range 26 {
			s.Require().Equal(studio(source.Cb[y*source.CStride+x], 240), planes[52*38+y*26+x], "Cb at %d,%d", x, y)
			s.Require().Equal(studio(source.Cr[y*source.CStride+x], 240), planes[52*38+26*19+y*26+x], "Cr at %d,%d", x, y)
		}
	}
}

// decodedPicture is a picture read back from a stream, cropped, in 4:2:0.
type decodedPicture struct {
	width, height int
	idrPicID      uint32
	y, cb, cr     []byte
}

// decodeIPCM reads an access unit of SPS, PPS and one IDR slice of I_PCM macroblocks, which is
// all the encoder writes, following ITU-T H.264 7.3. Anything else is an error.
func decodeIPCM(stream []byte) (decodedPicture, error) {
	var (
		sps struct {
			frameNumBits, mbWide, mbHigh, cropRight, cropBottom int
			seen                                                bool
		}
		deblockingControl, ppsSeen bool
	)
	for _, unit := range nalUnits(stream) {
		r := &bitReader{data: unit[1:]}
		switch kind := unit[0] & 0x1f; kind {
		case nalSPS:
			if profile := r.u(8); profile != 66 {
				return decodedPicture{}, fmt.Errorf("profile %d is not Baseline", profile)
			}
			r.u(8)
			r.u(8)
			r.ue()
			sps.frameNumBits = int(r.ue()) + 4
			if poc := r.ue(); poc != 2 {
				return decodedPicture{}, fmt.Errorf("pic_order_cnt_type %d", poc)
			}
			r.ue()
			r.u(1)
			sps.mbWide = int(r.ue()) + 1
			sps.mbHigh = int(r.ue()) + 1
			if r.u(1) != 1 {
				return decodedPicture{}, errors.New("fields are not read here")
			}
			r.u(1)
			if r.u(1) == 1 {
				if r.ue() != 0 {
					return decodedPicture{}, errors.New("a left crop is not read here")
				}
				sps.cropRight = 2 * int(r.ue())
				if r.ue() != 0 {
					return decodedPicture{}, errors.New("a top crop is not read here")
				}
				sps.cropBottom = 2 * int(r.ue())
			}
			if r.u(1) != 0 {
				return decodedPicture{}, errors.New("VUI is not read here")
			}
			if err := r.trailing(); err != nil {
				return decodedPicture{}, fmt.Errorf("SPS: %w", err)
			}
			sps.seen = true
		case nalPPS:
			r.ue()
			r.ue()
			if r.u(1) != 0 {
				return decodedPicture{}, errors.New("CABAC is not read here")
			}
			r.u(1)
			if r.ue() != 0 {
				return decodedPicture{}, errors.New("slice groups are not read here")
			}
			r.ue()
			r.ue()
			r.u(1)
			r.u(2)
			r.se()
			r.se()
			r.se()
			deblockingControl = r.u(1) == 1
			r.u(1)
			if r.u(1) != 0 {
				return decodedPicture{}, errors.New("redundant pictures are not read here")
			}
			if err := r.trailing(); err != nil {
				return decodedPicture{}, fmt.Errorf("PPS: %w", err)
			}
			ppsSeen = true
		case nalIDR:
			if !sps.seen || !ppsSeen {
				return decodedPicture{}, errors.New("a slice before its parameter sets")
			}
			if first := r.ue(); first != 0 {
				return decodedPicture{}, fmt.Errorf("first_mb_in_slice %d", first)
			}
			if sliceType := r.ue(); sliceType != 2 && sliceType != 7 {
				return decodedPicture{}, fmt.Errorf("slice_type %d is not I", sliceType)
			}
			r.ue()
			if frameNum := r.u(sps.frameNumBits); frameNum != 0 {
				return decodedPicture{}, fmt.Errorf("an IDR picture has frame_num %d", frameNum)
			}
			picture := decodedPicture{idrPicID: r.ue()}
			r.u(1)
			r.u(1)
			r.se()
			if deblockingControl {
				if idc := r.ue(); idc != 1 {
					r.se()
					r.se()
				}
			}
			lumaWide, lumaHigh := sps.mbWide*16, sps.mbHigh*16
			y, cb, cr := make([]byte, lumaWide*lumaHigh), make([]byte, lumaWide*lumaHigh/4), make([]byte, lumaWide*lumaHigh/4)
			for mb := range sps.mbWide * sps.mbHigh {
				if mbType := r.ue(); mbType != mbIPCM {
					return decodedPicture{}, fmt.Errorf("macroblock %d has mb_type %d", mb, mbType)
				}
				for r.pos%8 != 0 {
					if r.u(1) != 0 {
						return decodedPicture{}, fmt.Errorf("macroblock %d: pcm_alignment_zero_bit is 1", mb)
					}
				}
				mbX, mbY := mb%sps.mbWide, mb/sps.mbWide
				for row := range 16 {
					for col := range 16 {
						y[(mbY*16+row)*lumaWide+mbX*16+col] = byte(r.u(8))
					}
				}
				for _, plane := range [][]byte{cb, cr} {
					for row := range 8 {
						for col := range 8 {
							plane[(mbY*8+row)*lumaWide/2+mbX*8+col] = byte(r.u(8))
						}
					}
				}
			}
			if err := r.trailing(); err != nil {
				return decodedPicture{}, fmt.Errorf("slice: %w", err)
			}
			picture.width, picture.height = lumaWide-sps.cropRight, lumaHigh-sps.cropBottom
			picture.y = crop(y, lumaWide, picture.width, picture.height)
			picture.cb = crop(cb, lumaWide/2, picture.width/2, picture.height/2)
			picture.cr = crop(cr, lumaWide/2, picture.width/2, picture.height/2)
			return picture, nil
		default:
			return decodedPicture{}, fmt.Errorf("unexpected NAL unit type %d", kind)
		}
	}
	return decodedPicture{}, errors.New("no IDR slice")
}

func crop(plane []byte, stride, width, height int) []byte {
	out := make([]byte, 0, width*height)
	for row := range height {
		out = append(out, plane[row*stride:row*stride+width]...)
	}
	return out
}

// nalUnits splits an Annex B stream at its start codes and removes the emulation prevention
// bytes, returning each unit's header byte and RBSP.
func nalUnits(stream []byte) [][]byte {
	var units [][]byte
	var current []byte
	zeros, started := 0, false
	for _, b := range stream {
		switch {
		case zeros >= 2 && b == 1:
			if started {
				// The zeros before the start code belong to it.
				current = current[:len(current)-min(zeros, len(current))]
				units = append(units, current)
			}
			current, zeros, started = nil, 0, true
			continue
		case zeros >= 2 && b == 3:
			zeros = 0
			continue
		}
		current = append(current, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	if started && len(current) > 0 {
		units = append(units, current)
	}
	return units
}

type bitReader struct {
	data []byte
	pos  int
}

func (r *bitReader) u(n int) uint32 {
	var v uint32
	for range n {
		bit := uint32(0)
		if r.pos/8 < len(r.data) {
			bit = uint32(r.data[r.pos/8]>>(7-r.pos%8)) & 1
		}
		v = v<<1 | bit
		r.pos++
	}
	return v
}

func (r *bitReader) ue() uint32 {
	zeros := 0
	for r.u(1) == 0 && zeros < 32 {
		zeros++
	}
	return (1<<zeros - 1) + r.u(zeros)
}

func (r *bitReader) se() int32 {
	k := r.ue()
	if k%2 == 1 {
		return int32(k+1) / 2
	}
	return -int32(k / 2)
}

// trailing reads rbsp_trailing_bits and checks nothing follows them.
func (r *bitReader) trailing() error {
	if r.u(1) != 1 {
		return errors.New("no rbsp_stop_one_bit")
	}
	for r.pos%8 != 0 {
		if r.u(1) != 0 {
			return errors.New("an alignment bit is 1")
		}
	}
	if r.pos/8 != len(r.data) {
		return fmt.Errorf("%d bytes after the trailing bits", len(r.data)-r.pos/8)
	}
	return nil
}
