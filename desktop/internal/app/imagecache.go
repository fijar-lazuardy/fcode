package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

const (
	// maxImageCacheBytes bounds the decoded pictures kept for scrolling back,
	// besides those on screen.
	maxImageCacheBytes = 20 << 20
	// svgBytes is charged for a drawing, whose size in memory is not known.
	svgBytes = 64 << 10
)

// cachedImage is a chat image the view asked for: without src and err while it
// is fetched. The main thread's.
type cachedImage struct {
	imageState
	users int // the views that show it
	done  bool
	bytes int64
}

// imageCache is what a.images holds, the last shown last.
type imageCache struct {
	order []string
	total int64 // bytes of them all
}

// holdImage shows a picture, fetching it if it is not kept. It stays until it
// is let go.
func (a *App) holdImage(e *Env, r imageRef) *cachedImage {
	key := r.key()
	st := a.images[key]
	if st == nil {
		st = &cachedImage{users: 1}
		a.images[key] = st
		a.imageCache.order = append(a.imageCache.order, key)
		a.loadPicture(e, r, st)
		return st
	}
	st.users++
	if i := slices.Index(a.imageCache.order, key); i >= 0 {
		a.imageCache.order = append(slices.Delete(a.imageCache.order, i, i+1), key)
	}
	return st
}

func (a *App) letImageGo(st *cachedImage) {
	st.users--
	a.trimImages()
}

// trimImages forgets the pictures no view shows, oldest first, while they are
// too many, and the failed ones, so that they are tried again.
func (a *App) trimImages() {
	c := &a.imageCache
	c.order = slices.DeleteFunc(c.order, func(key string) bool {
		st := a.images[key]
		if st.users > 0 || !st.done || st.err == nil && c.total <= maxImageCacheBytes {
			return false
		}
		c.total -= st.bytes
		delete(a.images, key)
		return true
	})
}

func pictureBytes(src ui.ImageSource) int64 {
	switch src := src.(type) {
	case *ui.Bitmap:
		w, h := src.Size()
		return int64(w) * int64(h) * 4
	case *ui.SVG:
		return svgBytes
	}
	return 0
}
