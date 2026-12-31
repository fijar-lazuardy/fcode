package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
)

// decodeFavicon decodes a picture MyGo knows, or an ICO file, which it does not.
func decodeFavicon(data []byte) (ui.ImageSource, error) {
	if entry := largestICOEntry(data); entry != nil {
		if !bytes.HasPrefix(entry, []byte("\x89PNG")) {
			img, err := decodeICOBitmap(entry)
			if err != nil {
				return nil, err
			}
			return ui.NewBitmap(shrinkIcon(img)), nil
		}
		data = entry
	}
	src, _, _, err := decodeWithin(data, projectIconPixels)
	return src, err
}

// shrinkIcon scales an icon down to the size project icons are kept at.
func shrinkIcon(img image.Image) image.Image {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	long := max(w, h)
	if long <= projectIconPixels {
		return img
	}
	small := image.NewNRGBA(image.Rect(0, 0, max(1, w*projectIconPixels/long), max(1, h*projectIconPixels/long)))
	xdraw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	return small
}

var errBadIcon = errors.New("not an icon this app can read")

// largestICOEntry is the largest picture of an ICO file, a PNG or a bitmap
// without its file header. It is nil for other files.
func largestICOEntry(data []byte) []byte {
	if len(data) < 6 || !bytes.HasPrefix(data, []byte{0, 0, 1, 0}) {
		return nil
	}
	var out []byte
	best := 0
	for i := range int(binary.LittleEndian.Uint16(data[4:])) {
		at := 6 + 16*i
		if at+16 > len(data) {
			break
		}
		width := int(data[at])
		if width == 0 {
			width = 256
		}
		depth := int(binary.LittleEndian.Uint16(data[at+6:]))
		size, start := uint64(binary.LittleEndian.Uint32(data[at+8:])), uint64(binary.LittleEndian.Uint32(data[at+12:]))
		if rank := width<<16 | depth; rank > best && start+size <= uint64(len(data)) {
			best, out = rank, data[start:start+size]
		}
	}
	return out
}

// decodeICOBitmap decodes a bitmap of an ICO file: a DIB whose height counts
// the picture and, after it, a mask with a bit set for each clear pixel.
func decodeICOBitmap(dib []byte) (image.Image, error) {
	const header, fileHeader, v4Header = 40, 14, 108
	le := binary.LittleEndian
	if len(dib) < header || le.Uint32(dib) != header {
		return nil, errBadIcon
	}
	w, h, depth := int(int32(le.Uint32(dib[4:]))), int(int32(le.Uint32(dib[8:])))/2, int(le.Uint16(dib[14:]))
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 {
		return nil, errBadIcon
	}
	colors := 0
	if depth <= 8 {
		if colors = int(le.Uint32(dib[32:])); colors <= 0 || colors > 1<<depth {
			colors = 1 << depth
		}
	}
	pixels := header + 4*colors
	mask := pixels + (w*depth+31)/32*4*h
	maskRow := (w + 31) / 32 * 4
	if mask > len(dib) {
		return nil, errBadIcon
	}
	// The decoder reads alpha only below a newer header, which is longer.
	info := bytes.Clone(dib[:header])
	le.PutUint32(info[8:], uint32(h))
	if depth == 32 {
		le.PutUint32(info, v4Header)
		info = append(info, make([]byte, v4Header-header)...)
	}
	file := make([]byte, fileHeader)
	copy(file, "BM")
	le.PutUint32(file[10:], uint32(fileHeader+len(info)+4*colors))
	src, err := bmp.Decode(bytes.NewReader(append(append(file, info...), dib[header:mask]...)))
	if err != nil {
		return nil, err
	}
	img, ok := src.(*image.NRGBA) // drawing would lose the color where alpha is zero
	if !ok {
		img = image.NewNRGBA(src.Bounds())
		draw.Draw(img, img.Bounds(), src, image.Point{}, draw.Src)
	}
	if depth == 32 && !clearAlpha(img) {
		return img, nil
	}
	for y := range h {
		row := mask + maskRow*(h-1-y)
		if row+maskRow > len(dib) {
			continue
		}
		for x := range w {
			alpha := byte(0xff)
			if dib[row+x/8]&(0x80>>(x%8)) != 0 {
				alpha = 0
			}
			img.Pix[img.PixOffset(x, y)+3] = alpha
		}
	}
	return img, nil
}

// clearAlpha reports a picture without any alpha, which older tools left at
// zero, leaving it to the mask.
func clearAlpha(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return false
		}
	}
	return true
}
