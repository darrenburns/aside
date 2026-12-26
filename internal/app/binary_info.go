package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	binaryInspectTimeout       = 2 * time.Second
	binaryHeaderPeekBytes      = 64
	binaryDiffWindowBytes      = 64 * 1024
	binaryPrefixReadBytes      = 4096
	maxBinaryImagePreviewBytes = 4 * 1024 * 1024
	maxBinaryStoredGridW       = 64
	maxBinaryStoredGridH       = 40
)

type binaryCategory int

const (
	binaryCatGeneric binaryCategory = iota
	binaryCatImage
	binaryCatAudio
	binaryCatVideo
	binaryCatFont
	binaryCatArchive
	binaryCatDocument
	binaryCatExecutable
	binaryCatDatabase
)

type pixelRGBA struct {
	R, G, B, A uint8
}

// pixelGrid holds a compact pre-sampled RGBA pixel buffer that can be
// downsampled quickly to fit any terminal viewport without retaining raw files.
type pixelGrid struct {
	Width    int
	Height   int
	Pixels   []pixelRGBA
	HasAlpha bool
}

func (g *pixelGrid) at(x, y int) pixelRGBA {
	if g == nil || x < 0 || y < 0 || x >= g.Width || y >= g.Height {
		return pixelRGBA{}
	}
	return g.Pixels[y*g.Width+x]
}

// binarySideInfo captures read-only metadata for one side (old or new) of a
// binary file in a snapshot.
type binarySideInfo struct {
	Exists          bool
	HasSize         bool
	Size            int64
	Header          []byte
	GitOID          string
	SHA256          string
	ImageWidth      int
	ImageHeight     int
	ImageColorModel string
	ImagePreview    *pixelGrid
	PreviewSkipped  string
}

// binaryFileInfo summarizes everything Aside can learn about a binary file from
// diff headers and (when available) read-only repository/working-tree blobs.
type binaryFileInfo struct {
	Path             string
	OldPath          string
	Status           diffFileStatusKind
	Category         binaryCategory
	FormatShort      string
	FormatDetail     string
	OldMode          string
	NewMode          string
	Similarity       int
	Old              binarySideInfo
	New              binarySideInfo
	FirstDiffOffset  int // -1 when unknown or identical in inspected window
	DiffCheckedBytes int
	DifferInHeader   []bool
	CompareNote      string
}

func (b *binaryFileInfo) primarySide() binarySideInfo {
	if b == nil {
		return binarySideInfo{}
	}
	if b.New.Exists || len(b.New.Header) > 0 || b.New.HasSize {
		return b.New
	}
	return b.Old
}

func (b *binaryFileInfo) hasImagePreview() bool {
	return b != nil && (b.New.ImagePreview != nil || b.Old.ImagePreview != nil)
}

func (b *binaryFileInfo) hasBothImagePreviews() bool {
	return b != nil && b.Old.ImagePreview != nil && b.New.ImagePreview != nil
}

type binaryKey struct{ snapshot, from, path, note string }

func (a *Aside) inspectBinaryFile(file *DiffFile, compareNote string) *binaryFileInfo {
	if file == nil {
		return nil
	}
	key := binaryKey{a.review.Current, a.compareFrom, file.DisplayPath, compareNote}
	if a.binaryMeta != nil {
		if cached, ok := a.binaryMeta[key]; ok {
			return cached
		}
	}
	if a.async() && a.review.Repo != "" {
		if !a.readingBinary {
			a.loadBinary(a.workspace, file, key)
		}
		// The diff already tells us the path, modes and file type. Show
		// those while the repository supplies bytes for the preview.
		return buildBinaryFileInfo(nil, a.compareFrom, file, compareNote)
	}
	info := buildBinaryFileInfo(a.review, a.compareFrom, file, compareNote)
	if a.binaryMeta == nil {
		a.binaryMeta = map[binaryKey]*binaryFileInfo{}
	}
	a.binaryMeta[key] = info
	return info
}

func (a *Aside) loadBinary(w *workspace, file *DiffFile, key binaryKey) {
	w.readingBinary = true
	r, from := w.review, w.compareFrom
	go func() {
		info := buildBinaryFileInfo(r, from, file, key.note)
		a.dispatch(func() {
			w.readingBinary = false
			if w.review.Current == r.Current && w.review.LastCapture.Equal(r.LastCapture) {
				if w.binaryMeta == nil {
					w.binaryMeta = map[binaryKey]*binaryFileInfo{}
				}
				w.binaryMeta[key] = info
			}
			// Coalesce rapid navigation into a single follow-up for the
			// last selected binary. Leave cursor, composer and scroll alone.
			if w.activeBinary == nil || w.files[w.active] == nil {
				return
			}
			next := binaryKey{w.review.Current, w.compareFrom, w.active, w.activeBinary.CompareNote}
			if latest := w.binaryMeta[next]; latest != nil {
				w.activeBinary = latest
				if a.workspace == w {
					a.bump()
				}
			} else {
				a.loadBinary(w, w.files[w.active], next)
			}
		})
	}()
}

func buildBinaryFileInfo(r *Review, compareFrom string, file *DiffFile, compareNote string) *binaryFileInfo {
	_, status := diffFileStatus(file)
	info := &binaryFileInfo{
		Path:            file.DisplayPath,
		OldPath:         file.OldPath,
		Status:          status,
		FirstDiffOffset: -1,
		CompareNote:     compareNote,
	}

	// Parse diff headers first so diff-only snapshots still carry rich metadata.
	parseBinaryDiffHeaders(file, info)
	if info.Status == diffFileStatusAdded {
		info.New.Exists = true
	} else if info.Status == diffFileStatusDeleted {
		info.Old.Exists = true
	} else if info.Status == diffFileStatusUnchanged {
		info.New.Exists = true
	} else {
		info.Old.Exists = true
		info.New.Exists = true
	}

	// Inspect actual bytes from Git or working tree when a local checkout exists.
	var oldWindow, newWindow []byte
	if r != nil && r.Repo != "" {
		if st, err := os.Stat(r.Repo); err == nil && st.IsDir() {
			oldWindow, newWindow = inspectBinarySides(r, compareFrom, file, info)
		}
	}

	// Classify format using detected magic bytes first, refined by file extension.
	sampleHeader := info.New.Header
	if len(sampleHeader) == 0 {
		sampleHeader = info.Old.Header
	}
	info.Category, info.FormatShort, info.FormatDetail = classifyBinaryFile(file.DisplayPath, sampleHeader)

	// Compute byte-level difference summary when both sides have readable bytes.
	if len(oldWindow) > 0 && len(newWindow) > 0 {
		info.DiffCheckedBytes = min(len(oldWindow), len(newWindow))
		for i := 0; i < info.DiffCheckedBytes; i++ {
			if oldWindow[i] != newWindow[i] {
				info.FirstDiffOffset = i
				break
			}
		}
		if info.FirstDiffOffset < 0 && len(oldWindow) != len(newWindow) {
			info.FirstDiffOffset = info.DiffCheckedBytes
		}
		headerLen := min(binaryHeaderPeekBytes, max(len(info.Old.Header), len(info.New.Header)))
		if headerLen > 0 {
			info.DifferInHeader = make([]bool, headerLen)
			for i := 0; i < headerLen; i++ {
				hasOld := i < len(info.Old.Header)
				hasNew := i < len(info.New.Header)
				if hasOld != hasNew || (hasOld && info.Old.Header[i] != info.New.Header[i]) {
					info.DifferInHeader[i] = true
				}
			}
		}
	}

	return info
}

func parseBinaryDiffHeaders(file *DiffFile, info *binaryFileInfo) {
	if file == nil || info == nil {
		return
	}
	for _, line := range file.Headers {
		switch {
		case strings.HasPrefix(line, "new file mode "):
			info.NewMode = strings.TrimSpace(strings.TrimPrefix(line, "new file mode "))
		case strings.HasPrefix(line, "deleted file mode "):
			info.OldMode = strings.TrimSpace(strings.TrimPrefix(line, "deleted file mode "))
		case strings.HasPrefix(line, "old mode "):
			info.OldMode = strings.TrimSpace(strings.TrimPrefix(line, "old mode "))
		case strings.HasPrefix(line, "new mode "):
			info.NewMode = strings.TrimSpace(strings.TrimPrefix(line, "new mode "))
		case strings.HasPrefix(line, "similarity index "):
			raw := strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(line, "similarity index ")), "%")
			if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 100 {
				info.Similarity = n
			}
		case strings.HasPrefix(line, "index "):
			fields := strings.Fields(strings.TrimPrefix(line, "index "))
			if len(fields) >= 1 {
				if left, right, ok := strings.Cut(fields[0], ".."); ok {
					if !isZeroHash(left) {
						info.Old.GitOID = shortOID(left)
					}
					if !isZeroHash(right) {
						info.New.GitOID = shortOID(right)
					}
				}
			}
			if len(fields) >= 2 && info.NewMode == "" && info.OldMode == "" {
				info.OldMode = fields[1]
				info.NewMode = fields[1]
			}
		}
	}
}

func isZeroHash(s string) bool {
	if s == "" {
		return true
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

func shortOID(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

func inspectBinarySides(r *Review, compareFrom string, file *DiffFile, info *binaryFileInfo) (oldWindow, newWindow []byte) {
	snap, ok := r.Snapshots[r.Current]
	if !ok {
		return nil, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), binaryInspectTimeout)
	defer cancel()

	oldPath := file.OldPath
	newPath := file.NewPath
	if info.Status == diffFileStatusUnchanged {
		oldPath = ""
		newPath = file.DisplayPath
	}

	type sideTarget struct {
		path     string
		rev      string
		worktree bool
	}

	var oldTarget, newTarget sideTarget
	if compareFrom != "" {
		if fromSnap, ok := r.Snapshots[compareFrom]; ok {
			if fromSnap.Head != "working-tree" && oldPath != "" {
				oldTarget = sideTarget{path: oldPath, rev: snapshotTree(fromSnap)}
			}
		}
		if newPath != "" {
			if snap.Head == "working-tree" {
				newTarget = sideTarget{path: newPath, worktree: true}
			} else {
				newTarget = sideTarget{path: newPath, rev: snapshotTree(snap)}
			}
		}
	} else {
		if oldPath != "" {
			if rev := snapshotOldTree(r, snap); rev != "" && rev != "working-tree" {
				oldTarget = sideTarget{path: oldPath, rev: rev}
			}
		}
		if newPath != "" {
			if snap.Head == "working-tree" {
				if info.Status == diffFileStatusUnchanged && snap.Base != "" {
					// Unchanged file in working-tree snapshot lives in snap.Base,
					// or working tree if untracked/present. Prefer working tree if present.
					newTarget = sideTarget{path: newPath, rev: snap.Base, worktree: true}
				} else {
					newTarget = sideTarget{path: newPath, worktree: true}
				}
			} else if rev := snapshotTree(snap); rev != "" {
				newTarget = sideTarget{path: newPath, rev: rev}
			}
		}
	}

	wantImagePreview := mayBeDecodableImagePath(file.DisplayPath)

	readSide := func(target sideTarget, dst *binarySideInfo) []byte {
		if target.path == "" {
			return nil
		}
		if target.worktree {
			if data, ok := readWorktreeBinarySide(r.Repo, target.path, wantImagePreview, dst); ok {
				return data
			}
			// Fall back to git commit if worktree read failed and rev is known.
			if target.rev == "" {
				return nil
			}
		}
		if target.rev == "" {
			return nil
		}
		return readGitBinarySide(ctx, r.Repo, target.rev, target.path, wantImagePreview, dst)
	}

	oldWindow = readSide(oldTarget, &info.Old)
	newWindow = readSide(newTarget, &info.New)
	return oldWindow, newWindow
}

func mayBeDecodableImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	}
	return false
}

func readWorktreeBinarySide(repo, relPath string, wantImagePreview bool, dst *binarySideInfo) ([]byte, bool) {
	full := filepath.Join(repo, relPath)
	info, err := os.Lstat(full)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, false
	}
	dst.Exists = true
	dst.HasSize = true
	dst.Size = info.Size()

	f, err := os.Open(full)
	if err != nil {
		return nil, true
	}
	defer f.Close()

	// Always read a small prefix first to inspect magic bytes (even if extension
	// doesn't match, e.g. a PNG saved without extension).
	headBuf := make([]byte, binaryPrefixReadBytes)
	n, _ := io.ReadFull(f, headBuf)
	headBuf = headBuf[:n]
	if len(headBuf) == 0 {
		return nil, true
	}

	isDecodableImg := wantImagePreview || looksLikeDecodableImage(headBuf)
	readLimit := int64(binaryDiffWindowBytes)
	if isDecodableImg && info.Size() <= maxBinaryImagePreviewBytes {
		readLimit = info.Size()
	}

	var data []byte
	if int64(len(headBuf)) >= info.Size() || int64(len(headBuf)) >= readLimit {
		data = headBuf
	} else {
		restLen := min(info.Size(), readLimit) - int64(len(headBuf))
		rest := make([]byte, restLen)
		rn, _ := io.ReadFull(f, rest)
		data = append(headBuf, rest[:rn]...)
	}

	populateBinarySideFromBytes(data, info.Size(), isDecodableImg, dst)
	if len(data) > binaryDiffWindowBytes {
		return data[:binaryDiffWindowBytes], true
	}
	return data, true
}

func readGitBinarySide(ctx context.Context, repo, rev, relPath string, wantImagePreview bool, dst *binarySideInfo) []byte {
	spec := rev + ":" + relPath
	if strings.ContainsAny(spec, "\n\r") {
		return nil
	}
	checkOut, err := gitBatch(ctx, repo, "--batch-check", []string{spec})
	if err != nil {
		return nil
	}
	fields := strings.Fields(strings.TrimSpace(string(checkOut)))
	if len(fields) != 3 || fields[1] != "blob" {
		return nil
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return nil
	}
	dst.Exists = true
	dst.HasSize = true
	dst.Size = size
	if dst.GitOID == "" {
		dst.GitOID = shortOID(fields[0])
	}
	if size == 0 {
		return nil
	}

	readLimit := int64(binaryDiffWindowBytes)
	if wantImagePreview && size <= maxBinaryImagePreviewBytes {
		readLimit = size
	}
	data := readGitBlobPrefix(ctx, repo, spec, min(size, readLimit))
	if len(data) == 0 {
		return nil
	}
	isDecodableImg := wantImagePreview || looksLikeDecodableImage(data)
	// If magic bytes reveal a decodable image even without an image extension,
	// read the rest (bounded by maxBinaryImagePreviewBytes) for thumbnail decoding.
	if isDecodableImg && !wantImagePreview && size <= maxBinaryImagePreviewBytes && int64(len(data)) < size {
		if full := readGitBlobPrefix(ctx, repo, spec, size); len(full) > 0 {
			data = full
		}
	}

	populateBinarySideFromBytes(data, size, isDecodableImg, dst)
	if len(data) > binaryDiffWindowBytes {
		return data[:binaryDiffWindowBytes]
	}
	return data
}

func readGitBlobPrefix(parentCtx context.Context, repo, spec string, limit int64) []byte {
	if limit <= 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(parentCtx)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "cat-file", "blob", spec)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil
	}
	if err := cmd.Start(); err != nil {
		return nil
	}
	buf := make([]byte, limit)
	n, _ := io.ReadFull(bufio.NewReaderSize(stdout, min(int(limit), 32*1024)), buf)
	_ = stdout.Close()
	cancel()
	_ = cmd.Wait()
	return buf[:n]
}

func populateBinarySideFromBytes(data []byte, totalSize int64, isDecodableImg bool, dst *binarySideInfo) {
	if len(data) == 0 {
		return
	}
	peek := min(len(data), binaryHeaderPeekBytes)
	dst.Header = append([]byte(nil), data[:peek]...)
	if int64(len(data)) == totalSize {
		sum := sha256.Sum256(data)
		dst.SHA256 = hex.EncodeToString(sum[:])[:12]
	}

	// Extract image dimensions from headers (works even if the full image was not loaded).
	if w, h, model, ok := extractImageHeaderMetadata(data); ok {
		dst.ImageWidth = w
		dst.ImageHeight = h
		dst.ImageColorModel = model
	}

	if isDecodableImg {
		if totalSize > maxBinaryImagePreviewBytes {
			dst.PreviewSkipped = fmt.Sprintf("larger than %s", formatByteSize(maxBinaryImagePreviewBytes))
			return
		}
		if int64(len(data)) == totalSize {
			img, _, err := image.Decode(bytes.NewReader(data))
			if err == nil && img != nil {
				b := img.Bounds()
				if b.Dx() > 0 && b.Dy() > 0 {
					dst.ImageWidth = b.Dx()
					dst.ImageHeight = b.Dy()
					if dst.ImageColorModel == "" {
						dst.ImageColorModel = imageColorModelName(img.ColorModel())
					}
					dst.ImagePreview = resampleImageToGrid(img, maxBinaryStoredGridW, maxBinaryStoredGridH)
				}
			}
		}
	}
}

func looksLikeDecodableImage(header []byte) bool {
	if len(header) >= 8 && bytes.Equal(header[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return true
	}
	if len(header) >= 3 && header[0] == 0xff && header[1] == 0xd8 && header[2] == 0xff {
		return true
	}
	if len(header) >= 6 && (bytes.Equal(header[:6], []byte("GIF87a")) || bytes.Equal(header[:6], []byte("GIF89a"))) {
		return true
	}
	return false
}

func extractImageHeaderMetadata(data []byte) (w, h int, model string, ok bool) {
	// PNG IHDR (first 26 bytes).
	if len(data) >= 26 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) && bytes.Equal(data[12:16], []byte("IHDR")) {
		w = int(binary.BigEndian.Uint32(data[16:20]))
		h = int(binary.BigEndian.Uint32(data[20:24]))
		switch data[25] {
		case 0:
			model = "Grayscale"
		case 2:
			model = "RGB"
		case 3:
			model = "Indexed"
		case 4:
			model = "Gray+Alpha"
		case 6:
			model = "RGBA"
		}
		return w, h, model, w > 0 && h > 0
	}
	// GIF header (first 10 bytes).
	if len(data) >= 10 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		w = int(binary.LittleEndian.Uint16(data[6:8]))
		h = int(binary.LittleEndian.Uint16(data[8:10]))
		return w, h, "Indexed", w > 0 && h > 0
	}
	// WebP header (VP8 / VP8L / VP8X).
	if len(data) >= 30 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		chunk := string(data[12:16])
		switch chunk {
		case "VP8X":
			w = 1 + (int(data[24]) | int(data[25])<<8 | int(data[26])<<16)
			h = 1 + (int(data[27]) | int(data[28])<<8 | int(data[29])<<16)
			if data[20]&0x10 != 0 {
				model = "RGBA"
			} else {
				model = "RGB"
			}
			return w, h, model, w > 0 && h > 0
		case "VP8L":
			if data[20] == 0x2f {
				bits := binary.LittleEndian.Uint32(data[21:25])
				w = int(bits&0x3fff) + 1
				h = int((bits>>14)&0x3fff) + 1
				return w, h, "Lossless", w > 0 && h > 0
			}
		case "VP8 ":
			if data[23] == 0x9d && data[24] == 0x01 && data[25] == 0x2a {
				w = int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
				h = int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
				return w, h, "Lossy", w > 0 && h > 0
			}
		}
	}
	// BMP header (first 26 bytes).
	if len(data) >= 26 && data[0] == 'B' && data[1] == 'M' {
		dibSize := binary.LittleEndian.Uint32(data[14:18])
		if dibSize >= 40 {
			w = int(int32(binary.LittleEndian.Uint32(data[18:22])))
			h = int(int32(binary.LittleEndian.Uint32(data[22:26])))
			if h < 0 {
				h = -h
			}
			return w, h, "RGB", w > 0 && h > 0
		}
	}
	// ICO header: pick largest icon entry.
	if len(data) >= 22 && bytes.Equal(data[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
		count := int(binary.LittleEndian.Uint16(data[4:6]))
		for i := 0; i < count && 6+i*16+2 <= len(data); i++ {
			ew := int(data[6+i*16])
			eh := int(data[6+i*16+1])
			if ew == 0 {
				ew = 256
			}
			if eh == 0 {
				eh = 256
			}
			if ew*eh > w*h {
				w, h = ew, eh
			}
		}
		if w > 0 && h > 0 {
			return w, h, "Icon", true
		}
	}
	// Fall back to Go stdlib DecodeConfig (handles JPEG SOF markers etc.).
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height, imageColorModelName(cfg.ColorModel), true
	}
	return 0, 0, "", false
}

func imageColorModelName(m color.Model) string {
	switch m {
	case color.RGBAModel, color.RGBA64Model:
		return "RGBA"
	case color.NRGBAModel, color.NRGBA64Model:
		return "RGBA"
	case color.YCbCrModel:
		return "RGB"
	case color.GrayModel, color.Gray16Model:
		return "Grayscale"
	case color.CMYKModel:
		return "CMYK"
	default:
		if _, ok := m.(color.Palette); ok {
			return "Indexed"
		}
		return ""
	}
}

// resampleImageToGrid converts img to a compact pre-sampled pixelGrid using
// premultiplied-alpha area averaging so downscaled edges stay crisp and clean.
func resampleImageToGrid(img image.Image, maxW, maxH int) *pixelGrid {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 || maxW <= 0 || maxH <= 0 {
		return nil
	}
	dstW, dstH := fitDimensions(srcW, srcH, maxW, maxH)
	grid := &pixelGrid{
		Width:  dstW,
		Height: dstH,
		Pixels: make([]pixelRGBA, dstW*dstH),
	}
	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy0 := float64(dy) * scaleY
		sy1 := float64(dy+1) * scaleY
		iy0 := int(math.Floor(sy0))
		iy1 := int(math.Ceil(sy1))
		if iy1 > srcH {
			iy1 = srcH
		}
		if iy1 <= iy0 {
			iy1 = min(srcH, iy0+1)
		}
		for dx := 0; dx < dstW; dx++ {
			sx0 := float64(dx) * scaleX
			sx1 := float64(dx+1) * scaleX
			ix0 := int(math.Floor(sx0))
			ix1 := int(math.Ceil(sx1))
			if ix1 > srcW {
				ix1 = srcW
			}
			if ix1 <= ix0 {
				ix1 = min(srcW, ix0+1)
			}

			var sumR, sumG, sumB, sumA, totalW float64
			for sy := iy0; sy < iy1; sy++ {
				wy := min(float64(sy+1), sy1) - max(float64(sy), sy0)
				if wy <= 0 {
					wy = 1
				}
				for sx := ix0; sx < ix1; sx++ {
					wx := min(float64(sx+1), sx1) - max(float64(sx), sx0)
					if wx <= 0 {
						wx = 1
					}
					w := float64(wx * wy)
					r16, g16, b16, a16 := img.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					// img.At().RGBA() already returns alpha-premultiplied 16-bit values.
					// Explicit conversions stop the compiler fusing multiply-adds, which
					// would round previews differently on arm64 and amd64.
					sumR += float64(float64(r16) * w)
					sumG += float64(float64(g16) * w)
					sumB += float64(float64(b16) * w)
					sumA += float64(float64(a16) * w)
					totalW += w
				}
			}

			var px pixelRGBA
			if totalW > 0 {
				avgA := sumA / totalW
				px.A = clampUint8(math.Round(avgA / 257.0))
				if sumA > 0 {
					px.R = clampUint8(math.Round((sumR / sumA) * 255.0))
					px.G = clampUint8(math.Round((sumG / sumA) * 255.0))
					px.B = clampUint8(math.Round((sumB / sumA) * 255.0))
				}
			}
			if px.A < 250 {
				grid.HasAlpha = true
			}
			grid.Pixels[dy*dstW+dx] = px
		}
	}
	return grid
}

// downsampleGrid scales a stored pixelGrid cleanly to fit maxW × maxH pixels
// (where maxH is typically 2 × terminal rows) preserving aspect ratio.
func downsampleGrid(src *pixelGrid, maxW, maxH int) *pixelGrid {
	if src == nil || src.Width <= 0 || src.Height <= 0 || maxW <= 0 || maxH <= 0 {
		return nil
	}
	dstW, dstH := fitDimensions(src.Width, src.Height, maxW, maxH)
	// Allow tiny pixel-art sprites (e.g. 8x8) to upscale cleanly up to 2x.
	if src.Width <= 8 && src.Height <= 8 && src.Width*2 <= maxW && src.Height*2 <= maxH {
		dstW, dstH = src.Width*2, src.Height*2
	}
	if dstW == src.Width && dstH == src.Height {
		return src
	}

	dst := &pixelGrid{
		Width:    dstW,
		Height:   dstH,
		Pixels:   make([]pixelRGBA, dstW*dstH),
		HasAlpha: src.HasAlpha,
	}
	scaleX := float64(src.Width) / float64(dstW)
	scaleY := float64(src.Height) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy0 := float64(dy) * scaleY
		sy1 := float64(dy+1) * scaleY
		iy0 := int(math.Floor(sy0))
		iy1 := int(math.Ceil(sy1))
		if iy1 > src.Height {
			iy1 = src.Height
		}
		if iy1 <= iy0 {
			iy1 = min(src.Height, iy0+1)
		}
		for dx := 0; dx < dstW; dx++ {
			sx0 := float64(dx) * scaleX
			sx1 := float64(dx+1) * scaleX
			ix0 := int(math.Floor(sx0))
			ix1 := int(math.Ceil(sx1))
			if ix1 > src.Width {
				ix1 = src.Width
			}
			if ix1 <= ix0 {
				ix1 = min(src.Width, ix0+1)
			}

			var sumR, sumG, sumB, sumA, totalW float64
			for sy := iy0; sy < iy1; sy++ {
				wy := min(float64(sy+1), sy1) - max(float64(sy), sy0)
				if wy <= 0 {
					wy = 1
				}
				for sx := ix0; sx < ix1; sx++ {
					wx := min(float64(sx+1), sx1) - max(float64(sx), sx0)
					if wx <= 0 {
						wx = 1
					}
					w := float64(wx * wy)
					p := src.Pixels[sy*src.Width+sx]
					af := float64(p.A) / 255.0
					sumR += float64(float64(p.R) * af * w)
					sumG += float64(float64(p.G) * af * w)
					sumB += float64(float64(p.B) * af * w)
					sumA += float64(float64(p.A) * w)
					totalW += w
				}
			}

			var px pixelRGBA
			if totalW > 0 {
				px.A = clampUint8(math.Round(sumA / totalW))
				if sumA > 0 {
					px.R = clampUint8(math.Round((sumR * 255.0) / sumA))
					px.G = clampUint8(math.Round((sumG * 255.0) / sumA))
					px.B = clampUint8(math.Round((sumB * 255.0) / sumA))
				}
			}
			if px.A < 250 {
				dst.HasAlpha = true
			}
			dst.Pixels[dy*dstW+dx] = px
		}
	}
	return dst
}

func fitDimensions(srcW, srcH, maxW, maxH int) (int, int) {
	if srcW <= maxW && srcH <= maxH {
		return max(1, srcW), max(1, srcH)
	}
	scale := min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	w := max(1, int(math.Round(float64(srcW)*scale)))
	h := max(1, int(math.Round(float64(srcH)*scale)))
	if w > maxW {
		w = maxW
	}
	if h > maxH {
		h = maxH
	}
	return w, h
}

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

// classifyBinaryFile identifies the category, concise label, and descriptive
// detail for a binary file from its magic header bytes and/or extension.
func classifyBinaryFile(path string, header []byte) (binaryCategory, string, string) {
	ext := strings.ToLower(filepath.Ext(path))
	lowerBase := strings.ToLower(filepath.Base(path))

	// 1. Magic-byte inspection (most authoritative when bytes are present).
	if len(header) >= 4 {
		switch {
		case len(header) >= 8 && bytes.Equal(header[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
			return binaryCatImage, "PNG image", "Portable Network Graphics"
		case header[0] == 0xff && header[1] == 0xd8 && header[2] == 0xff:
			return binaryCatImage, "JPEG image", "Joint Photographic Experts Group"
		case len(header) >= 6 && (bytes.Equal(header[:6], []byte("GIF87a")) || bytes.Equal(header[:6], []byte("GIF89a"))):
			return binaryCatImage, "GIF image", string(header[:6])
		case len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WEBP")):
			return binaryCatImage, "WebP image", "RIFF WebP"
		case len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WAVE")):
			return binaryCatAudio, "WAV audio", "RIFF WAVE"
		case len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("AVI ")):
			return binaryCatVideo, "AVI video", "RIFF AVI"
		case bytes.Equal(header[:4], []byte{0x00, 'a', 's', 'm'}):
			detail := "WebAssembly module"
			if len(header) >= 8 {
				ver := binary.LittleEndian.Uint32(header[4:8])
				detail = fmt.Sprintf("WebAssembly module · v%d", ver)
			}
			return binaryCatExecutable, "WebAssembly", detail
		case bytes.Equal(header[:4], []byte{0x7f, 'E', 'L', 'F'}):
			return binaryCatExecutable, "ELF binary", describeELFHeader(header)
		case isMachOMagic(header):
			return binaryCatExecutable, "Mach-O binary", describeMachOHeader(header, ext)
		case bytes.Equal(header[:4], []byte{0xca, 0xfe, 0xba, 0xbe}):
			if ext == ".class" || (len(header) >= 8 && binary.BigEndian.Uint32(header[4:8]) > 20) {
				return binaryCatExecutable, "Java bytecode", "JVM class file"
			}
			return binaryCatExecutable, "Mach-O universal", "Multi-architecture binary"
		case len(header) >= 5 && bytes.Equal(header[:5], []byte("%PDF-")):
			ver := extractPDFVersion(header)
			if ver != "" {
				return binaryCatDocument, "PDF document", "PDF " + ver
			}
			return binaryCatDocument, "PDF document", "Portable Document Format"
		case len(header) >= 16 && bytes.Equal(header[:16], []byte("SQLite format 3\x00")):
			return binaryCatDatabase, "SQLite database", "SQLite 3"
		case bytes.Equal(header[:4], []byte("PAR1")):
			return binaryCatDatabase, "Parquet data", "Apache Parquet columnar store"
		case bytes.Equal(header[:4], []byte("wOF2")):
			return binaryCatFont, "WOFF2 font", "Web Open Font Format 2"
		case bytes.Equal(header[:4], []byte("wOFF")):
			return binaryCatFont, "WOFF font", "Web Open Font Format"
		case bytes.Equal(header[:4], []byte("OTTO")):
			return binaryCatFont, "OpenType font", "CFF outlines"
		case bytes.Equal(header[:4], []byte{0x00, 0x01, 0x00, 0x00}) && (ext == ".ttf" || ext == ".ttc" || ext == ".otf"):
			return binaryCatFont, "TrueType font", "SFNT outlines"
		case bytes.Equal(header[:4], []byte("fLaC")):
			return binaryCatAudio, "FLAC audio", "Free Lossless Audio Codec"
		case bytes.Equal(header[:4], []byte("OggS")):
			return binaryCatAudio, "Ogg media", "Ogg container"
		case bytes.Equal(header[:3], []byte("ID3")):
			return binaryCatAudio, "MP3 audio", "MPEG audio with ID3 tag"
		case bytes.Equal(header[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}):
			if ext == ".webm" {
				return binaryCatVideo, "WebM video", "EBML / WebM"
			}
			return binaryCatVideo, "Matroska video", "EBML / MKV"
		case len(header) >= 12 && bytes.Equal(header[4:8], []byte("ftyp")):
			brand := strings.TrimSpace(string(header[8:12]))
			switch brand {
			case "avif", "avis":
				return binaryCatImage, "AVIF image", "AV1 Image File Format"
			case "heic", "heix", "hevc", "mif1":
				return binaryCatImage, "HEIF image", "High Efficiency Image Format"
			case "M4A", "M4B":
				return binaryCatAudio, "M4A audio", "ISO Base Media audio"
			case "qt":
				return binaryCatVideo, "QuickTime video", "MOV container"
			default:
				return binaryCatVideo, "MP4 media", "ISO Base Media (" + brand + ")"
			}
		case bytes.Equal(header[:4], []byte("8BPS")):
			return binaryCatImage, "Photoshop file", "Adobe PSD"
		case bytes.Equal(header[:4], []byte("icns")):
			return binaryCatImage, "macOS icon", "Apple Icon Image"
		case bytes.Equal(header[:4], []byte{0x00, 0x00, 0x01, 0x00}):
			return binaryCatImage, "ICO icon", "Windows Icon"
		case bytes.Equal(header[:4], []byte{'I', 'I', '*', 0x00}) || bytes.Equal(header[:4], []byte{'M', 'M', 0x00, '*'}):
			return binaryCatImage, "TIFF image", "Tagged Image File Format"
		case bytes.Equal(header[:4], []byte{'P', 'K', 0x03, 0x04}) || bytes.Equal(header[:4], []byte{'P', 'K', 0x05, 0x06}):
			return classifyZipExtension(ext)
		case bytes.Equal(header[:2], []byte{0x1f, 0x8b}):
			if strings.HasSuffix(lowerBase, ".tar.gz") || ext == ".tgz" {
				return binaryCatArchive, "Tarball (gzip)", "Gzip-compressed tar archive"
			}
			return binaryCatArchive, "Gzip archive", "Gzip compressed data"
		case bytes.Equal(header[:4], []byte{0x28, 0xb5, 0x2f, 0xfd}):
			return binaryCatArchive, "Zstandard archive", "zstd compressed data"
		case len(header) >= 6 && bytes.Equal(header[:6], []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}):
			return binaryCatArchive, "XZ archive", "LZMA2 compressed data"
		case bytes.Equal(header[:3], []byte("BZh")):
			return binaryCatArchive, "Bzip2 archive", "bzip2 compressed data"
		case len(header) >= 6 && bytes.Equal(header[:6], []byte{'7', 'z', 0xbc, 0xaf, 0x27, 0x1c}):
			return binaryCatArchive, "7-Zip archive", "7z container"
		case len(header) >= 7 && bytes.Equal(header[:7], []byte{'R', 'a', 'r', '!', 0x1a, 0x07, 0x00}) ||
			(len(header) >= 8 && bytes.Equal(header[:8], []byte{'R', 'a', 'r', '!', 0x1a, 0x07, 0x01, 0x00})):
			return binaryCatArchive, "RAR archive", "RAR container"
		case bytes.Equal(header[:2], []byte("BM")):
			return binaryCatImage, "BMP image", "Windows Bitmap"
		case bytes.Equal(header[:2], []byte("MZ")) && (ext == ".exe" || ext == ".dll" || ext == ".sys" || ext == ".ocx"):
			return binaryCatExecutable, "PE binary", "Windows executable / library"
		}
	}

	// 2. Extension fallback (covers diff-only snapshots and files without magic headers).
	if strings.HasSuffix(lowerBase, ".tar.gz") || ext == ".tgz" {
		return binaryCatArchive, "Tarball (gzip)", "Gzip-compressed tar archive"
	}
	if strings.HasSuffix(lowerBase, ".tar.xz") || strings.HasSuffix(lowerBase, ".tar.zst") || strings.HasSuffix(lowerBase, ".tar.bz2") {
		return binaryCatArchive, "Compressed tarball", "Tar archive"
	}

	switch ext {
	case ".png":
		return binaryCatImage, "PNG image", "Portable Network Graphics"
	case ".jpg", ".jpeg":
		return binaryCatImage, "JPEG image", "Joint Photographic Experts Group"
	case ".gif":
		return binaryCatImage, "GIF image", "Graphics Interchange Format"
	case ".webp":
		return binaryCatImage, "WebP image", "WebP image asset"
	case ".bmp":
		return binaryCatImage, "BMP image", "Bitmap image"
	case ".ico":
		return binaryCatImage, "ICO icon", "Icon asset"
	case ".icns":
		return binaryCatImage, "macOS icon", "Apple Icon Image"
	case ".tif", ".tiff":
		return binaryCatImage, "TIFF image", "Tagged Image File Format"
	case ".avif":
		return binaryCatImage, "AVIF image", "AV1 Image File Format"
	case ".heic", ".heif":
		return binaryCatImage, "HEIF image", "High Efficiency Image Format"
	case ".psd":
		return binaryCatImage, "Photoshop file", "Adobe PSD"

	case ".mp3":
		return binaryCatAudio, "MP3 audio", "MPEG audio"
	case ".wav":
		return binaryCatAudio, "WAV audio", "Waveform audio"
	case ".flac":
		return binaryCatAudio, "FLAC audio", "Lossless audio"
	case ".ogg", ".opus":
		return binaryCatAudio, "Ogg audio", "Ogg / Opus audio"
	case ".m4a", ".aac":
		return binaryCatAudio, "AAC audio", "Advanced Audio Coding"

	case ".mp4", ".m4v":
		return binaryCatVideo, "MP4 video", "MPEG-4 video"
	case ".webm":
		return binaryCatVideo, "WebM video", "WebM video"
	case ".mov":
		return binaryCatVideo, "QuickTime video", "MOV video"
	case ".mkv":
		return binaryCatVideo, "Matroska video", "MKV video"
	case ".avi":
		return binaryCatVideo, "AVI video", "Audio Video Interleave"

	case ".woff2":
		return binaryCatFont, "WOFF2 font", "Web Open Font Format 2"
	case ".woff":
		return binaryCatFont, "WOFF font", "Web Open Font Format"
	case ".ttf", ".ttc":
		return binaryCatFont, "TrueType font", "SFNT font"
	case ".otf":
		return binaryCatFont, "OpenType font", "OpenType font"
	case ".eot":
		return binaryCatFont, "EOT font", "Embedded OpenType font"

	case ".zip":
		return binaryCatArchive, "ZIP archive", "ZIP compressed container"
	case ".gz", ".gzip":
		return binaryCatArchive, "Gzip archive", "Gzip compressed data"
	case ".zst", ".zstd":
		return binaryCatArchive, "Zstandard archive", "zstd compressed data"
	case ".xz", ".lzma":
		return binaryCatArchive, "XZ archive", "LZMA compressed data"
	case ".bz2":
		return binaryCatArchive, "Bzip2 archive", "bzip2 compressed data"
	case ".7z":
		return binaryCatArchive, "7-Zip archive", "7z container"
	case ".rar":
		return binaryCatArchive, "RAR archive", "RAR container"
	case ".tar":
		return binaryCatArchive, "TAR archive", "Tape archive"
	case ".dmg", ".pkg", ".deb", ".rpm", ".msi":
		return binaryCatArchive, strings.ToUpper(ext[1:]) + " package", "Installer package"
	case ".jar", ".war", ".ear":
		return binaryCatArchive, "Java archive", "ZIP-based JVM archive"
	case ".apk", ".ipa":
		return binaryCatArchive, "App bundle", "Mobile package archive"
	case ".whl":
		return binaryCatArchive, "Python wheel", "Built distribution archive"

	case ".pdf":
		return binaryCatDocument, "PDF document", "Portable Document Format"
	case ".docx", ".doc":
		return binaryCatDocument, "Word document", "Document asset"
	case ".xlsx", ".xls":
		return binaryCatDocument, "Spreadsheet", "Workbook asset"
	case ".pptx", ".ppt":
		return binaryCatDocument, "Presentation", "Slide deck asset"
	case ".epub":
		return binaryCatDocument, "EPUB book", "Electronic publication"

	case ".wasm":
		return binaryCatExecutable, "WebAssembly", "WebAssembly module"
	case ".exe", ".dll":
		return binaryCatExecutable, "Windows binary", "PE executable / library"
	case ".so", ".dylib", ".a", ".o":
		return binaryCatExecutable, "Compiled object", "Native object / library"
	case ".class":
		return binaryCatExecutable, "Java bytecode", "JVM class file"
	case ".pyc":
		return binaryCatExecutable, "Python bytecode", "Compiled Python module"

	case ".db", ".sqlite", ".sqlite3":
		return binaryCatDatabase, "SQLite database", "Embedded SQL database"
	case ".parquet":
		return binaryCatDatabase, "Parquet data", "Apache Parquet columnar store"
	case ".arrow", ".feather":
		return binaryCatDatabase, "Arrow data", "Apache Arrow IPC"
	case ".pb", ".binpb":
		return binaryCatDatabase, "Protobuf binary", "Protocol Buffers wire data"
	case ".safetensors", ".onnx", ".pt", ".gguf":
		return binaryCatDatabase, "Model weights", strings.TrimPrefix(ext, ".") + " tensor data"
	case ".pkl", ".pickle":
		return binaryCatDatabase, "Pickle data", "Python serialized object"
	}

	if ext != "" && len(ext) <= 10 {
		return binaryCatGeneric, strings.ToUpper(ext[1:]) + " binary", "Binary data"
	}
	return binaryCatGeneric, "Binary data", "Non-text file"
}

func classifyZipExtension(ext string) (binaryCategory, string, string) {
	switch ext {
	case ".docx":
		return binaryCatDocument, "Word document", "OpenXML (ZIP)"
	case ".xlsx":
		return binaryCatDocument, "Spreadsheet", "OpenXML (ZIP)"
	case ".pptx":
		return binaryCatDocument, "Presentation", "OpenXML (ZIP)"
	case ".epub":
		return binaryCatDocument, "EPUB book", "ZIP-based ebook"
	case ".jar", ".war":
		return binaryCatArchive, "Java archive", "ZIP-based JVM archive"
	case ".apk":
		return binaryCatArchive, "Android APK", "ZIP-based app package"
	case ".whl":
		return binaryCatArchive, "Python wheel", "ZIP-based Python package"
	default:
		return binaryCatArchive, "ZIP archive", "ZIP compressed container"
	}
}

func isMachOMagic(h []byte) bool {
	if len(h) < 4 {
		return false
	}
	m := binary.BigEndian.Uint32(h[:4])
	return m == 0xfeedface || m == 0xcefaedfe || m == 0xfeedfacf || m == 0xcffaedfe
}

func describeMachOHeader(h []byte, _ string) string {
	m := binary.BigEndian.Uint32(h[:4])
	bits := "32-bit"
	le := false
	switch m {
	case 0xfeedfacf:
		bits = "64-bit"
	case 0xcffaedfe:
		bits = "64-bit"
		le = true
	case 0xcefaedfe:
		le = true
	}
	arch := ""
	if len(h) >= 8 {
		var cpu uint32
		if le {
			cpu = binary.LittleEndian.Uint32(h[4:8])
		} else {
			cpu = binary.BigEndian.Uint32(h[4:8])
		}
		switch cpu {
		case 0x0100000c:
			arch = "arm64"
		case 0x01000007:
			arch = "x86-64"
		case 7:
			arch = "x86"
		case 12:
			arch = "arm"
		}
	}
	if arch != "" {
		return fmt.Sprintf("Mach-O %s · %s", bits, arch)
	}
	return "Mach-O " + bits
}

func describeELFHeader(h []byte) string {
	bits := "ELF"
	if len(h) >= 5 {
		switch h[4] {
		case 1:
			bits = "ELF 32-bit"
		case 2:
			bits = "ELF 64-bit"
		}
	}
	arch := ""
	if len(h) >= 20 {
		var machine uint16
		if h[5] == 2 {
			machine = binary.BigEndian.Uint16(h[18:20])
		} else {
			machine = binary.LittleEndian.Uint16(h[18:20])
		}
		switch machine {
		case 0x3e:
			arch = "x86-64"
		case 0xb7:
			arch = "arm64"
		case 0x03:
			arch = "x86"
		case 0x28:
			arch = "arm"
		case 0xf3:
			arch = "RISC-V"
		}
	}
	if arch != "" {
		return bits + " · " + arch
	}
	return bits
}

func extractPDFVersion(h []byte) string {
	if len(h) < 8 || !bytes.HasPrefix(h, []byte("%PDF-")) {
		return ""
	}
	end := 5
	for end < len(h) && end < 12 {
		c := h[end]
		if (c >= '0' && c <= '9') || c == '.' {
			end++
		} else {
			break
		}
	}
	if end == 5 {
		return ""
	}
	return string(h[5:end])
}

func formatByteSize(n int64) string {
	if n < 0 {
		return "-" + formatByteSize(-n)
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	val := float64(n) / 1024.0
	unit := units[0]
	for i := 1; i < len(units) && val >= 1024.0; i++ {
		val /= 1024.0
		unit = units[i]
	}
	if val >= 100 {
		return fmt.Sprintf("%.0f %s", val, unit)
	}
	return fmt.Sprintf("%.1f %s", val, unit)
}

func formatByteDelta(oldSize, newSize int64) (label string, delta int64) {
	delta = newSize - oldSize
	if delta == 0 {
		return "same size", 0
	}
	sign := "+"
	abs := delta
	if delta < 0 {
		sign = "−"
		abs = -delta
	}
	if oldSize > 0 {
		pct := (float64(delta) / float64(oldSize)) * 100.0
		if math.Abs(pct) >= 10 {
			return fmt.Sprintf("%s%s (%s%.0f%%)", sign, formatByteSize(abs), sign, math.Abs(pct)), delta
		}
		if math.Abs(pct) >= 0.05 {
			return fmt.Sprintf("%s%s (%s%.1f%%)", sign, formatByteSize(abs), sign, math.Abs(pct)), delta
		}
	}
	return fmt.Sprintf("%s%s", sign, formatByteSize(abs)), delta
}

func formatFileMode(mode string) string {
	switch mode {
	case "100755":
		return "100755 (executable)"
	case "120000":
		return "120000 (symlink)"
	case "160000":
		return "160000 (submodule)"
	default:
		return mode
	}
}
