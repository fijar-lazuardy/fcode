package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// pictureFile is a picture to copy or save: what to call it, and its file.
type pictureFile struct {
	name string
	read func(ctx context.Context) ([]byte, error)
}

func (a *App) pictureFile(e *Env, r imageRef) pictureFile {
	name := r.title()
	if r.path != "" {
		name = path.Base(r.path) // its title may be a description
	}
	return pictureFile{name, func(ctx context.Context) ([]byte, error) {
		if r.diagram.svg != nil {
			return svgPNG(r.diagram.svg.WithDark(r.dark))
		}
		return a.fetchAsset(ctx, e, r.resource())
	}}
}

// pictureContext gives el the menu that copies or saves its picture.
func (a *App) pictureContext(el ui.Element, p func() pictureFile) ui.Element {
	return contextMenu(el, func(m *menu) { a.pictureMenu(m, p()) })
}

func (a *App) pictureMenu(m *menu, p pictureFile) {
	m.item(iconCopy, "Copy image").onClick(a.do(func() { a.copyPicture(p) }))
	m.item(iconDownload, "Save image…").onClick(a.do(func() { a.savePicture(p) }))
}

func (a *App) copyPicture(p pictureFile) {
	later(a, func(ctx context.Context) ([]byte, error) {
		data, err := p.read(ctx)
		if err != nil {
			return nil, err
		}
		return toPNG(data)
	}, func(data []byte, err error) {
		if err != nil {
			a.fail("Could not copy the image: " + friendly(err))
			return
		}
		a.refs.window.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
		a.say("Image copied")
	})
}

func (a *App) savePicture(p pictureFile) {
	later(a, func(ctx context.Context) (string, error) {
		data, err := p.read(ctx)
		if err != nil {
			return "", err
		}
		to, err := a.opts.SaveFile(pictureName(p.name, data))
		if err != nil || to == "" {
			return "", err
		}
		return to, os.WriteFile(to, data, 0o644)
	}, func(to string, err error) {
		switch {
		case err != nil:
			a.fail("Could not save the image: " + friendly(err))
		case to != "":
			a.say("Saved as " + filepath.Base(to))
		}
	})
}

// pictureName is a file name for a picture, with an ending that fits its data
// when the name has none of a picture's.
func pictureName(name string, data []byte) string {
	name = strings.TrimLeft(strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name), ".")
	if name == "" {
		name = "image"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return name
	}
	switch http.DetectContentType(data) {
	case "image/png":
		return name + ".png"
	case "image/jpeg":
		return name + ".jpg"
	case "image/gif":
		return name + ".gif"
	case "image/webp":
		return name + ".webp"
	}
	if _, err := ui.ParseSVG(data); err == nil {
		return name + ".svg"
	}
	return name
}

// toPNG turns a picture into PNG, the one format other apps paste.
func toPNG(data []byte) ([]byte, error) {
	if http.DetectContentType(data) == "image/png" {
		return data, nil
	}
	if _, _, err := imageDimensions(data); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		svg, serr := ui.ParseSVG(data)
		if serr != nil {
			return nil, err
		}
		return svgPNG(svg)
	}
	return encodePNG(upright(img, jpegOrientation(data)))
}

// svgPNG draws a vector picture at the size the viewer shows it in.
func svgPNG(svg *ui.SVG) ([]byte, error) {
	w, h := svg.Size()
	if w <= 0 || h <= 0 {
		return nil, errors.New("the image has no size")
	}
	pw, ph := fitWithin(w*4, h*4, diagramSide, diagramSide)
	return encodePNG(svg.Image(max(int(pw), 1), max(int(ph), 1), nil))
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	return buf.Bytes(), err
}

// jpegOrientation is how a camera was held, 1 to 8 as Exif has it, 1 being
// upright. PNG has no place for it that other apps read.
func jpegOrientation(data []byte) int {
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return 1
	}
	for at := 2; at+4 <= len(data) && data[at] == 0xff && data[at+1] != 0xda; {
		size := int(binary.BigEndian.Uint16(data[at+2:]))
		if size < 2 || at+2+size > len(data) {
			return 1
		}
		segment := data[at+4 : at+2+size]
		if tiff, ok := bytes.CutPrefix(segment, []byte("Exif\x00\x00")); ok && data[at+1] == 0xe1 {
			return tiffOrientation(tiff)
		}
		at += 2 + size
	}
	return 1
}

func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if tiff[0] == 'I' {
		order = binary.LittleEndian
	}
	dir := int64(order.Uint32(tiff[4:]))
	if dir+2 > int64(len(tiff)) {
		return 1
	}
	entries := tiff[dir+2:]
	for range order.Uint16(tiff[dir:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}

func upright(img image.Image, orientation int) image.Image {
	if orientation <= 1 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	size := image.Rect(0, 0, w, h)
	if orientation >= 5 {
		size = image.Rect(0, 0, h, w)
	}
	out := image.NewRGBA(size)
	for y := range h {
		for x := range w {
			var tx, ty int
			switch orientation {
			case 2:
				tx, ty = w-1-x, y
			case 3:
				tx, ty = w-1-x, h-1-y
			case 4:
				tx, ty = x, h-1-y
			case 5:
				tx, ty = y, x
			case 6:
				tx, ty = h-1-y, x
			case 7:
				tx, ty = h-1-y, w-1-x
			case 8:
				tx, ty = y, w-1-x
			}
			out.SetRGBA(tx, ty, src.RGBAAt(x, y))
		}
	}
	return out
}
