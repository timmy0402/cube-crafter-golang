package catalog

import (
	"context"
	"sync"
	"time"
)

const (
	// preloadConcurrency is how many pictures are fetched at once.
	preloadConcurrency = 8
	// PreloadTimeout is how long Preload waits for every picture together.
	PreloadTimeout = 15 * time.Second
)

// ObjectSource reads a stored object by key. *storage.Client is one.
type ObjectSource interface {
	GetObject(ctx context.Context, key string) ([]byte, error)
}

// ObjectKey is the storage key of a case's picture: "oll/21.png".
func ObjectKey(s Set, id string) string {
	return s.Key() + "/" + id + ".png"
}

// Images holds the pictures of the cases. The zero Images has none, so every
// case shows text only. Once Preload has returned it is only read, so it can
// be shared freely.
type Images struct {
	m map[imageKey][]byte
}

type imageKey struct {
	set Set
	id  string
}

// Get returns the PNG of a case, if it was loaded.
func (im Images) Get(s Set, id string) ([]byte, bool) {
	b, ok := im.m[imageKey{s, id}]
	return b, ok
}

// Len is how many pictures were loaded.
func (im Images) Len() int {
	return len(im.m)
}

// Report says how a Preload went.
type Report struct {
	Loaded  int
	Missing []string // the keys that didn't load, in set and group order
	Err     error    // the error of the first missing key
}

// Preload reads the picture of every case in every group from src,
// preloadConcurrency at a time, and gives up on those still missing after
// PreloadTimeout. A picture that fails is left out, and its case shows text
// only.
func Preload(ctx context.Context, src ObjectSource) (Images, Report) {
	ctx, cancel := context.WithTimeout(ctx, PreloadTimeout)
	defer cancel()

	type job struct {
		key  imageKey
		data []byte
		err  error
	}
	var jobs []job
	for _, s := range Sets {
		for _, g := range Groups(s) {
			for _, c := range g.Cases {
				jobs = append(jobs, job{key: imageKey{s, c.ID}})
			}
		}
	}

	slots := make(chan struct{}, preloadConcurrency)
	var wg sync.WaitGroup
	for i := range jobs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			j := &jobs[i]
			j.data, j.err = src.GetObject(ctx, ObjectKey(j.key.set, j.key.id))
		})
	}
	wg.Wait()

	im := Images{m: make(map[imageKey][]byte, len(jobs))}
	var r Report
	for _, j := range jobs {
		if j.err != nil {
			r.Missing = append(r.Missing, ObjectKey(j.key.set, j.key.id))
			if r.Err == nil {
				r.Err = j.err
			}
			continue
		}
		im.m[j.key] = j.data
	}
	r.Loaded = len(im.m)
	return im, r
}
