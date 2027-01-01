package qwen

import (
	"encoding/binary"
	"math"
)

// audioDurationMs measures an inline WAV or MP3 recording, which is the fallback for a
// response that reports no billed duration. Only a container it can measure is read: the
// MP3 scan looks for frame syncs anywhere in the bytes, so running it over a FLAC, Ogg,
// WebM or M4A file would find whole frames in its audio and bill a made-up length. A
// format it does not understand returns zero, since a wrong duration would bill the
// caller for something other than what they sent.
func audioDurationMs(audio []byte) int64 {
	switch audioMimeTypeForBytes(audio) {
	case "audio/wav":
		return wavDurationMs(audio)
	case "audio/mpeg":
		return mp3DurationMs(audio)
	}
	return 0
}

func wavDurationMs(audio []byte) int64 {
	if len(audio) < 12 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return 0
	}
	var byteRate, dataSize uint32
	for offset := 12; offset+8 <= len(audio); {
		id := string(audio[offset : offset+4])
		size := binary.LittleEndian.Uint32(audio[offset+4 : offset+8])
		body := offset + 8
		if id == "fmt " && size >= 16 && body+12 <= len(audio) {
			byteRate = binary.LittleEndian.Uint32(audio[body+8 : body+12])
		}
		if id == "data" {
			dataSize = size
			if int64(body)+int64(size) > int64(len(audio)) {
				dataSize = uint32(len(audio) - body)
			}
		}
		// RIFF chunks are padded to an even byte boundary.
		next := int64(body) + int64(size) + int64(size%2)
		if next <= int64(offset) || next > int64(len(audio)) {
			break
		}
		offset = int(next)
	}
	if byteRate == 0 || dataSize == 0 {
		return 0
	}
	return int64(math.Round(float64(dataSize) / float64(byteRate) * 1000))
}

// MPEG audio frame header tables for Layer III, which is the MP3 every provider returns.
var (
	mp3BitratesMPEG1 = [15]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	mp3BitratesMPEG2 = [15]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	mp3SampleRates   = map[int][3]int{
		3: {44100, 48000, 32000}, // MPEG 1
		2: {22050, 24000, 16000}, // MPEG 2
		0: {11025, 12000, 8000},  // MPEG 2.5
	}
)

// mp3DurationMs walks the Layer III frames of an MP3, skipping an ID3v2 tag first. It
// sums each frame's own duration, so both constant and variable bitrate files are measured
// without decoding the audio.
func mp3DurationMs(audio []byte) int64 {
	offset := 0
	if len(audio) >= 10 && string(audio[:3]) == "ID3" {
		size := int(audio[6]&0x7f)<<21 | int(audio[7]&0x7f)<<14 | int(audio[8]&0x7f)<<7 | int(audio[9]&0x7f)
		offset = 10 + size
	}
	var totalSamples int64
	var sampleRate int
	for offset+4 <= len(audio) {
		header := binary.BigEndian.Uint32(audio[offset : offset+4])
		if header&0xffe00000 != 0xffe00000 {
			offset++
			continue
		}
		version := int(header>>19) & 3
		layer := int(header>>17) & 3
		bitrateIndex := int(header>>12) & 0xf
		sampleRateIndex := int(header>>10) & 3
		padding := int(header>>9) & 1
		if version == 1 || layer != 1 || bitrateIndex == 0 || bitrateIndex == 15 || sampleRateIndex == 3 {
			offset++
			continue
		}
		rates, ok := mp3SampleRates[version]
		if !ok {
			offset++
			continue
		}
		rate := rates[sampleRateIndex]
		bitrate := mp3BitratesMPEG2[bitrateIndex]
		samplesPerFrame := int64(576)
		frameLength := 72 * bitrate * 1000 / rate
		if version == 3 {
			bitrate = mp3BitratesMPEG1[bitrateIndex]
			samplesPerFrame = 1152
			frameLength = 144 * bitrate * 1000 / rate
		}
		frameLength += padding
		if frameLength < 4 || offset+frameLength > len(audio) {
			break
		}
		totalSamples += samplesPerFrame
		sampleRate = rate
		offset += frameLength
	}
	if sampleRate == 0 || totalSamples == 0 {
		return 0
	}
	return int64(math.Round(float64(totalSamples) / float64(sampleRate) * 1000))
}
