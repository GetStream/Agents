package openailive

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Frames from a call are JPEG stills.
	_ "image/png"  // A frame sent on the socket can be a PNG.

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// A WebRTC session takes video only as H.264, and no H.264 encoder builds without cgo, which the
// router is built without. So each picture is coded here in the one form that needs no
// compression: an IDR picture of I_PCM macroblocks, which carry their samples as they are, in
// the Constrained Baseline profile every H.264 decoder reads (ITU-T H.264, 7.3).

// maxSide bounds the longer side of a picture, since an I_PCM picture costs 1.5 bytes a pixel
// and GPT-Live resizes what it is shown anyway: a 512 by 288 picture is 221 kB.
const maxSide = 512

// maxSourceSide bounds each side of a frame before it is decoded, since the header of a few bytes
// says how large a picture the decoder allocates, and a frame from a client can claim any size.
// A 4K screen share fits.
const maxSourceSide = 4096

const macroblock = 16

// H.264 syntax values this encoder writes.
const (
	nalIDR       = 5
	nalSPS       = 7
	nalPPS       = 8
	sliceI       = 7 // an I slice, and every slice of the picture is one
	mbIPCM       = 25
	frameNumBits = 4 // log2_max_frame_num, the least there is, since frame_num is always 0
)

// picture is one frame in 4:2:0 at studio range, its planes padded to whole macroblocks.
type picture struct {
	width, height  int
	mbWide, mbHigh int
	y, cb, cr      []byte
}

// pictureOf decodes a still into a picture.
func pictureOf(data []byte) (*picture, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: decode frame: %w", err))
	}
	if config.Width > maxSourceSide || config.Height > maxSourceSide {
		return nil, stack.Wrap(fmt.Errorf("openailive: each side of a frame has to be %d pixels or fewer", maxSourceSide))
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: decode frame: %w", err))
	}
	return pictureFrom(decoded)
}

// pictureFrom scales an image, by the mean of the pixels each sample covers, to fit within
// maxSide.
func pictureFrom(decoded image.Image) (*picture, error) {
	bounds := decoded.Bounds()
	if bounds.Dx() < 2 || bounds.Dy() < 2 {
		return nil, stack.Wrap(errors.New("openailive: a frame has to be at least 2 by 2 pixels"))
	}
	width, height := bounds.Dx(), bounds.Dy()
	if longer := max(width, height); longer > maxSide {
		width, height = width*maxSide/longer, height*maxSide/longer
	}
	// 4:2:0 cropping works in pairs of samples.
	width, height = max(2, width&^1), max(2, height&^1)

	p := &picture{width: width, height: height, mbWide: (width + macroblock - 1) / macroblock, mbHigh: (height + macroblock - 1) / macroblock}
	lumaWide, lumaHigh := p.mbWide*macroblock, p.mbHigh*macroblock
	// The padding outside the picture is cropped away, and is black rather than zero since
	// older decoders refuse a PCM sample of 0.
	p.y = bytes.Repeat([]byte{16}, lumaWide*lumaHigh)
	p.cb = bytes.Repeat([]byte{128}, lumaWide*lumaHigh/4)
	p.cr = bytes.Repeat([]byte{128}, lumaWide*lumaHigh/4)

	chromaWide := width / 2
	lumas, counts := make([]int, width*height), make([]int, width*height)
	blues, reds, chromaCounts := make([]int, width*height/4), make([]int, width*height/4), make([]int, width*height/4)
	for sy := bounds.Min.Y; sy < bounds.Max.Y; sy++ {
		y := (sy - bounds.Min.Y) * height / bounds.Dy()
		for sx := bounds.Min.X; sx < bounds.Max.X; sx++ {
			x := (sx - bounds.Min.X) * width / bounds.Dx()
			luma, blue, red := ycbcrAt(decoded, sx, sy)
			lumas[y*width+x] += int(luma)
			counts[y*width+x]++
			c := (y/2)*chromaWide + x/2
			blues[c] += int(blue)
			reds[c] += int(red)
			chromaCounts[c]++
		}
	}
	for y := range height {
		for x := range width {
			p.y[y*lumaWide+x] = studioLuma(lumas[y*width+x] / max(1, counts[y*width+x]))
		}
	}
	for y := range height / 2 {
		for x := range chromaWide {
			i := y*chromaWide + x
			n := max(1, chromaCounts[i])
			p.cb[y*lumaWide/2+x] = studioChroma(blues[i] / n)
			p.cr[y*lumaWide/2+x] = studioChroma(reds[i] / n)
		}
	}
	return p, nil
}

func ycbcrAt(img image.Image, x, y int) (uint8, uint8, uint8) {
	if planar, ok := img.(*image.YCbCr); ok {
		return planar.Y[planar.YOffset(x, y)], planar.Cb[planar.COffset(x, y)], planar.Cr[planar.COffset(x, y)]
	}
	r, g, b, _ := img.At(x, y).RGBA()
	return color.RGBToYCbCr(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// A stream with no VUI is read as studio range (H.264 E.2.1), while JPEG is full range.
func studioLuma(v int) byte   { return byte(16 + (v*219+127)/255) }
func studioChroma(v int) byte { return byte(16 + (v*224+127)/255) }

// keyframe is an IDR access unit in Annex B: SPS, PPS, then one slice of I_PCM macroblocks.
// Two IDR pictures in a row must differ in idr_pic_id (7.4.3), so the caller counts them.
func (p *picture) keyframe(idrPicID uint16) []byte {
	out := appendNAL(nil, nalSPS, p.sps())
	out = appendNAL(out, nalPPS, pps())

	var w bitWriter
	w.ue(0)      // first_mb_in_slice
	w.ue(sliceI) // slice_type
	w.ue(0)      // pic_parameter_set_id
	w.u(frameNumBits, 0)
	w.ue(uint32(idrPicID))
	w.u(1, 0) // no_output_of_prior_pics_flag
	w.u(1, 0) // long_term_reference_flag
	w.se(0)   // slice_qp_delta
	w.ue(1)   // disable_deblocking_filter_idc: samples go out as they came in
	lumaWide := p.mbWide * macroblock
	for mbY := range p.mbHigh {
		for mbX := range p.mbWide {
			w.ue(mbIPCM)
			w.align() // pcm_alignment_zero_bit
			for row := range macroblock {
				start := (mbY*macroblock+row)*lumaWide + mbX*macroblock
				w.bytes(p.y[start : start+macroblock])
			}
			for _, plane := range [][]byte{p.cb, p.cr} {
				for row := range macroblock / 2 {
					start := (mbY*macroblock/2+row)*lumaWide/2 + mbX*macroblock/2
					w.bytes(plane[start : start+macroblock/2])
				}
			}
		}
	}
	w.trailing()
	return appendNAL(out, nalIDR, w.out)
}

// sps is Constrained Baseline at level 3.1, profile-level-id 42e01f as the SDP offers it, with
// pictures numbered by decoding order (pic_order_cnt_type 2) and cropped to the picture.
func (p *picture) sps() []byte {
	var w bitWriter
	w.u(8, 66)   // profile_idc: Baseline
	w.u(8, 0xe0) // constraint_set0, 1 and 2: Constrained Baseline
	w.u(8, 31)   // level_idc
	w.ue(0)      // seq_parameter_set_id
	w.ue(frameNumBits - 4)
	w.ue(2) // pic_order_cnt_type
	w.ue(1) // max_num_ref_frames
	w.u(1, 0)
	w.ue(uint32(p.mbWide - 1))
	w.ue(uint32(p.mbHigh - 1))
	w.u(1, 1) // frame_mbs_only_flag
	w.u(1, 1) // direct_8x8_inference_flag
	right, bottom := p.mbWide*macroblock-p.width, p.mbHigh*macroblock-p.height
	if right > 0 || bottom > 0 {
		// Crop offsets count pairs of luma samples in 4:2:0.
		w.u(1, 1)
		w.ue(0)
		w.ue(uint32(right / 2))
		w.ue(0)
		w.ue(uint32(bottom / 2))
	} else {
		w.u(1, 0)
	}
	w.u(1, 0) // vui_parameters_present_flag
	w.trailing()
	return w.out
}

func pps() []byte {
	var w bitWriter
	w.ue(0)   // pic_parameter_set_id
	w.ue(0)   // seq_parameter_set_id
	w.u(1, 0) // entropy_coding_mode_flag: CAVLC
	w.u(1, 0) // bottom_field_pic_order_in_frame_present_flag
	w.ue(0)   // num_slice_groups_minus1
	w.ue(0)   // num_ref_idx_l0_default_active_minus1
	w.ue(0)   // num_ref_idx_l1_default_active_minus1
	w.u(1, 0) // weighted_pred_flag
	w.u(2, 0) // weighted_bipred_idc
	w.se(0)   // pic_init_qp_minus26
	w.se(0)   // pic_init_qs_minus26
	w.se(0)   // chroma_qp_index_offset
	w.u(1, 1) // deblocking_filter_control_present_flag
	w.u(1, 0) // constrained_intra_pred_flag
	w.u(1, 0) // redundant_pic_cnt_present_flag
	w.trailing()
	return w.out
}

// appendNAL appends one Annex B NAL unit, referenced, with emulation prevention bytes so no
// start code appears inside it (7.4.1).
func appendNAL(out []byte, kind byte, rbsp []byte) []byte {
	out = append(out, 0, 0, 0, 1, 3<<5|kind)
	zeros := 0
	for _, b := range rbsp {
		if zeros >= 2 && b <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// bitWriter writes an RBSP most significant bit first.
type bitWriter struct {
	out  []byte
	cur  byte
	used uint8
}

func (w *bitWriter) u(n int, v uint32) {
	for i := n - 1; i >= 0; i-- {
		w.cur = w.cur<<1 | byte(v>>i&1)
		w.used++
		if w.used == 8 {
			w.out = append(w.out, w.cur)
			w.cur, w.used = 0, 0
		}
	}
}

// ue is an unsigned Exp-Golomb code (9.1).
func (w *bitWriter) ue(v uint32) {
	code := uint64(v) + 1
	length := 0
	for c := code; c > 1; c >>= 1 {
		length++
	}
	w.u(length, 0)
	for i := length; i >= 0; i-- {
		w.u(1, uint32(code>>i&1))
	}
}

// se is a signed Exp-Golomb code (9.1.1).
func (w *bitWriter) se(v int32) {
	if v > 0 {
		w.ue(uint32(2*v - 1))
		return
	}
	w.ue(uint32(-2 * v))
}

func (w *bitWriter) align() {
	for w.used != 0 {
		w.u(1, 0)
	}
}

// bytes writes whole bytes, which only follows align.
func (w *bitWriter) bytes(b []byte) { w.out = append(w.out, b...) }

// trailing is rbsp_trailing_bits: a stop bit, then zeros to the byte.
func (w *bitWriter) trailing() {
	w.u(1, 1)
	w.align()
}
