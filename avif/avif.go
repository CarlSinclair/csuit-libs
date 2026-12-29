// Package avif writes AVIF pictures without cgo. The encoder is libavif with
// libaom, compiled to WebAssembly (avif.wasm.gz, taken from
// github.com/gen2brain/avif; licences are next to it), and wazero runs it.
//
// It is a package of its own so that only programs that write AVIF carry it.
package avif

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"runtime"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"golang.org/x/sys/cpu"
)

//go:embed avif.wasm.gz
var packed []byte

const (
	// Quality is a good setting for photos, about 80 KB at 1280x720.
	Quality = 55
	// speed goes from 0 to 10. Below 8 it takes several times as long for
	// files that are hardly smaller.
	speed    = 8
	yuv420   = 3
	maxBytes = 64 << 20
)

// ErrNoEngine means that this device cannot run the encoder at a usable speed.
var ErrNoEngine = errors.New("avif: this device cannot run the encoder")

// Encoder holds the prepared encoder, which takes some 100 MB of memory. Close
// it when there is nothing more to encode for now.
type Encoder struct {
	mu   sync.Mutex
	rt   wazero.Runtime
	code wazero.CompiledModule
}

// supported mirrors the check inside wazero, which leaves out Android although
// it works there like on any Linux. iPhones do not let apps make code.
func supported() bool {
	switch runtime.GOOS {
	case "linux", "android", "darwin", "freebsd", "windows":
	default:
		return false
	}
	switch runtime.GOARCH {
	case "amd64":
		return cpu.X86.HasSSE41
	case "arm64":
		return runtime.GOOS == "darwin" || runtime.GOOS == "windows" || cpu.ARM64.HasATOMICS
	}
	return false
}

// Open prepares the encoder. That takes seconds the first time and less after
// that if cacheDir, a folder it can write to, is given.
func Open(ctx context.Context, cacheDir string) (e *Encoder, err error) {
	if !supported() {
		return nil, fmt.Errorf("%w: %s/%s", ErrNoEngine, runtime.GOOS, runtime.GOARCH)
	}
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("avif: unpack encoder: %w", err)
	}
	wasm, err := io.ReadAll(z)
	if err != nil {
		return nil, fmt.Errorf("avif: unpack encoder: %w", err)
	}
	conf := wazero.NewRuntimeConfigCompiler().WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesThreads)
	if cacheDir != "" {
		cache, err := wazero.NewCompilationCacheWithDir(cacheDir)
		if err != nil {
			return nil, fmt.Errorf("avif: open cache: %w", err)
		}
		conf = conf.WithCompilationCache(cache)
	}
	var rt wazero.Runtime
	defer func() {
		// wazero panics where the system does not let it make code.
		if p := recover(); p != nil {
			err = fmt.Errorf("%w: %v", ErrNoEngine, p)
		}
		if err != nil {
			e = nil
			if rt != nil {
				err = errors.Join(err, rt.Close(ctx))
			}
		}
	}()
	rt = wazero.NewRuntimeWithConfig(ctx, conf)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, fmt.Errorf("avif: start encoder: %w", err)
	}
	code, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("avif: prepare encoder: %w", err)
	}
	return &Encoder{rt: rt, code: code}, nil
}

func (e *Encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rt == nil {
		return nil
	}
	err := e.rt.Close(context.Background())
	e.rt = nil
	if err != nil {
		return fmt.Errorf("avif: close encoder: %w", err)
	}
	return nil
}

// Encode writes a picture. Quality goes from 0 to 100.
func (e *Encoder) Encode(img image.Image, quality int) (out []byte, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rt == nil {
		return nil, errors.New("avif: encoder is closed")
	}
	ctx := context.Background()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w <= 0 || h <= 0 || w > maxBytes/4/h {
		return nil, fmt.Errorf("avif: cannot encode %dx%d", w, h)
	}
	pic, ok := img.(*image.RGBA)
	if !ok || pic.Stride != 4*w || pic.Rect.Min != (image.Point{}) {
		pic = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(pic, pic.Rect, img, img.Bounds().Min, draw.Src)
	}
	// A fresh copy each time, so nothing is left over in its memory.
	mod, err := e.rt.InstantiateModule(ctx, e.code, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("avif: start encoder: %w", err)
	}
	defer func() { err = errors.Join(err, mod.Close(ctx)) }()
	call := func(name string, args ...uint64) (uint32, error) {
		r, err := mod.ExportedFunction(name).Call(ctx, args...)
		if err != nil {
			return 0, fmt.Errorf("avif: %s: %w", name, err)
		}
		if len(r) != 1 || uint32(r[0]) == 0 {
			return 0, fmt.Errorf("avif: %s failed", name)
		}
		return uint32(r[0]), nil
	}
	in, err := call("malloc", uint64(4*w*h))
	if err != nil {
		return nil, err
	}
	size, err := call("malloc", 8)
	if err != nil {
		return nil, err
	}
	if !mod.Memory().Write(in, pic.Pix[:4*w*h]) {
		return nil, errors.New("avif: picture does not fit in the encoder")
	}
	q := uint64(max(0, min(quality, 100)))
	at, err := call("encode", uint64(in), uint64(w), uint64(h), uint64(size), q, q, speed, yuv420, 0)
	if err != nil {
		return nil, err
	}
	n, ok := mod.Memory().ReadUint32Le(size)
	b, ok2 := mod.Memory().Read(at, n)
	if !ok || !ok2 || n == 0 {
		return nil, errors.New("avif: encoder gave nothing back")
	}
	return bytes.Clone(b), nil
}
