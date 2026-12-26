package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestClassifyBinaryFileMagicAndExtensions(tt *testing.T) {
	cases := []struct {
		name     string
		path     string
		header   []byte
		wantCat  binaryCategory
		wantName string
		wantSub  string
	}{
		{"png magic", "assets/logo.png", []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, binaryCatImage, "PNG image", "Portable Network Graphics"},
		{"jpeg magic", "photo.jpg", []byte{0xff, 0xd8, 0xff, 0xe0}, binaryCatImage, "JPEG image", "Joint Photographic Experts Group"},
		{"gif magic", "anim.gif", []byte("GIF89a\x10\x00\x10\x00"), binaryCatImage, "GIF image", "GIF89a"},
		{"webp magic", "hero.webp", []byte("RIFF\x24\x00\x00\x00WEBP"), binaryCatImage, "WebP image", "RIFF WebP"},
		{"wasm magic", "engine.wasm", []byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00}, binaryCatExecutable, "WebAssembly", "WebAssembly module · v1"},
		{"elf x86_64", "tool", []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0x3e, 0x00}, binaryCatExecutable, "ELF binary", "ELF 64-bit · x86-64"},
		{"macho arm64", "aside", []byte{0xcf, 0xfa, 0xed, 0xfe, 0x0c, 0x00, 0x00, 0x01}, binaryCatExecutable, "Mach-O binary", "Mach-O 64-bit · arm64"},
		{"pdf magic", "spec.pdf", []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3"), binaryCatDocument, "PDF document", "PDF 1.7"},
		{"sqlite magic", "cache.db", []byte("SQLite format 3\x00"), binaryCatDatabase, "SQLite database", "SQLite 3"},
		{"woff2 magic", "inter.woff2", []byte("wOF2\x00\x01\x00\x00"), binaryCatFont, "WOFF2 font", "Web Open Font Format 2"},
		{"zip magic", "bundle.zip", []byte{'P', 'K', 0x03, 0x04, 0x14, 0x00}, binaryCatArchive, "ZIP archive", "ZIP compressed container"},
		{"docx zip magic", "report.docx", []byte{'P', 'K', 0x03, 0x04, 0x14, 0x00}, binaryCatDocument, "Word document", "OpenXML (ZIP)"},
		{"gzip tarball", "release.tar.gz", []byte{0x1f, 0x8b, 0x08, 0x00}, binaryCatArchive, "Tarball (gzip)", "Gzip-compressed tar archive"},
		{"zstd magic", "dump.zst", []byte{0x28, 0xb5, 0x2f, 0xfd}, binaryCatArchive, "Zstandard archive", "zstd compressed data"},
		{"mp3 magic", "chime.mp3", []byte("ID3\x03\x00\x00"), binaryCatAudio, "MP3 audio", "MPEG audio with ID3 tag"},
		{"wav magic", "beep.wav", []byte("RIFF\x24\x00\x00\x00WAVE"), binaryCatAudio, "WAV audio", "RIFF WAVE"},
		{"mp4 magic", "demo.mp4", []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, binaryCatVideo, "MP4 media", "ISO Base Media (isom)"},
		{"diff-only png", "logo.png", nil, binaryCatImage, "PNG image", "Portable Network Graphics"},
		{"diff-only font", "ui.ttf", nil, binaryCatFont, "TrueType font", "SFNT font"},
		{"unknown bin", "blob.bin", []byte{0xde, 0xad, 0xbe, 0xef}, binaryCatGeneric, "BIN binary", "Binary data"},
	}
	for _, tc := range cases {
		tt.Run(tc.name, func(t *testing.T) {
			cat, short, detail := classifyBinaryFile(tc.path, tc.header)
			require.Equal(t, tc.wantCat, cat)
			require.Equal(t, tc.wantName, short)
			require.Equal(t, tc.wantSub, detail)
		})
	}
}

func TestParseBinaryDiffHeadersAndFormatters(tt *testing.T) {
	file := &DiffFile{
		OldPath:     "old/icon.png",
		NewPath:     "new/icon.png",
		DisplayPath: "new/icon.png",
		IsBinary:    true,
		Headers: []string{
			"diff --git a/old/icon.png b/new/icon.png",
			"similarity index 82%",
			"rename from old/icon.png",
			"rename to new/icon.png",
			"old mode 100644",
			"new mode 100755",
			"index a1b2c3d4e5f6..9876543210ab",
			"Binary files a/old/icon.png and b/new/icon.png differ",
		},
	}
	info := &binaryFileInfo{FirstDiffOffset: -1}
	parseBinaryDiffHeaders(file, info)
	require.Equal(tt, 82, info.Similarity)
	require.Equal(tt, "100644", info.OldMode)
	require.Equal(tt, "100755", info.NewMode)
	require.Equal(tt, "a1b2c3d4e5", info.Old.GitOID)
	require.Equal(tt, "9876543210", info.New.GitOID)

	require.Equal(tt, "0 B", formatByteSize(0))
	require.Equal(tt, "512 B", formatByteSize(512))
	require.Equal(tt, "1.5 KiB", formatByteSize(1536))
	require.Equal(tt, "2.5 MiB", formatByteSize(2621440))

	delta, n := formatByteDelta(1000, 1500)
	require.Equal(tt, int64(500), n)
	require.Equal(tt, "+500 B (+50%)", delta)

	delta, n = formatByteDelta(2048, 1024)
	require.Equal(tt, int64(-1024), n)
	require.Equal(tt, "−1.0 KiB (−50%)", delta)

	delta, n = formatByteDelta(500, 500)
	require.Equal(tt, int64(0), n)
	require.Equal(tt, "same size", delta)

	require.Equal(tt, "100755 (executable)", formatFileMode("100755"))
	require.Equal(tt, "100644", formatFileMode("100644"))
}

func TestExtractImageHeaderMetadata(tt *testing.T) {
	// PNG IHDR
	pngBytes := makeTestBadgePNG(tt, 64, 48, false)
	w, h, model, ok := extractImageHeaderMetadata(pngBytes)
	require.True(tt, ok)
	require.Equal(tt, 64, w)
	require.Equal(tt, 48, h)
	require.Equal(tt, "RGBA", model)

	// WebP VP8X
	webp := make([]byte, 30)
	copy(webp[0:4], "RIFF")
	copy(webp[8:12], "WEBP")
	copy(webp[12:16], "VP8X")
	webp[20] = 0x10 // alpha bit
	// width-1 = 1279 (0x04ff), height-1 = 719 (0x02cf)
	webp[24], webp[25], webp[26] = 0xff, 0x04, 0x00
	webp[27], webp[28], webp[29] = 0xcf, 0x02, 0x00
	w, h, model, ok = extractImageHeaderMetadata(webp)
	require.True(tt, ok)
	require.Equal(tt, 1280, w)
	require.Equal(tt, 720, h)
	require.Equal(tt, "RGBA", model)

	// BMP
	bmp := make([]byte, 26)
	bmp[0], bmp[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(bmp[14:18], 40)
	binary.LittleEndian.PutUint32(bmp[18:22], 320)
	binary.LittleEndian.PutUint32(bmp[22:26], 240)
	w, h, model, ok = extractImageHeaderMetadata(bmp)
	require.True(tt, ok)
	require.Equal(tt, 320, w)
	require.Equal(tt, 240, h)
	require.Equal(tt, "RGB", model)
}

// makeTestBadgePNG synthesizes a crisp, distinctive geometric badge with alpha
// transparency so image previews look vivid in tests and snapshots.
func makeTestBadgePNG(tt *testing.T, w, h int, warm bool) []byte {
	tt.Helper()
	// Explicit conversions stop fused multiply-adds, so every architecture
	// generates the same bytes.
	hypot := func(x, y float64) float64 { return math.Sqrt(float64(x*x) + float64(y*y)) }
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w-1)/2.0, float64(h-1)/2.0
	rad := min(cx, cy) * 0.88
	inner := rad * 0.44
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			dist := hypot(dx, dy)
			if dist > rad {
				continue // transparent corner -> reveals checkerboard
			}
			// Soft anti-aliased edge.
			alpha := uint8(255)
			if dist > rad-1.5 {
				f := max(0, (rad-dist)/1.5)
				alpha = uint8(math.Round(f * 255))
			}
			tDiag := clampFloat((float64(x)/float64(max(1, w-1))+float64(y)/float64(max(1, h-1)))/2.0, 0, 1)
			var r, g, b uint8
			if warm {
				// Sunset amber -> coral -> blossom pink with glowing diamond core.
				r = uint8(math.Round(246 + float64((235-246)*tDiag)))
				g = uint8(math.Round(186 + float64((98-186)*tDiag)))
				b = uint8(math.Round(96 + float64((148-96)*tDiag)))
				if math.Abs(dx)+math.Abs(dy) < inner {
					r, g, b = 255, 244, 214
				}
			} else {
				// Ocean cyan -> deep sapphire with bright crescent ring.
				r = uint8(math.Round(86 + float64((74-86)*tDiag)))
				g = uint8(math.Round(210 + float64((116-210)*tDiag)))
				b = uint8(math.Round(226 + float64((238-226)*tDiag)))
				if dist < inner && hypot(dx-float64(inner*0.35), dy+float64(inner*0.2)) > inner*0.62 {
					r, g, b = 228, 246, 255
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: alpha})
		}
	}
	var buf bytes.Buffer
	require.NoError(tt, png.Encode(&buf, img))
	return buf.Bytes()
}

func makeBinaryShowcaseRepo(tt *testing.T) (string, ReviewStore, *Review) {
	tt.Helper()
	repo := fixtureRepo(tt)
	require.NoError(tt, os.MkdirAll(filepath.Join(repo, "assets"), 0755))
	require.NoError(tt, os.MkdirAll(filepath.Join(repo, "pkg", "runtime"), 0755))

	// Committed baseline files.
	oldPNG := makeTestBadgePNG(tt, 64, 64, false)
	oldWasm := append([]byte{
		0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
		0x01, 0x07, 0x01, 0x60, 0x02, 0x7f, 0x7f, 0x01,
		0x7f, 0x03, 0x02, 0x01, 0x00, 0x07, 0x07, 0x01,
		0x03, 'a', 'd', 'd', 0x00, 0x00, 0x0a, 0x09,
	}, bytes.Repeat([]byte{0x20, 0x00, 0x20, 0x01, 0x6a, 0x0b}, 420)...)
	oldZip := append([]byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}, bytes.Repeat([]byte{0x42, 0x00, 0xff}, 120)...)
	unchangedBin := []byte{0x00, 0x53, 0x51, 0x4c, 0x00, 0x01, 0x02, 0x03, 0xde, 0xad, 0xbe, 0xef}

	require.NoError(tt, os.WriteFile(filepath.Join(repo, "assets", "badge.png"), oldPNG, 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "pkg", "runtime", "engine.wasm"), oldWasm, 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "assets", "legacy.zip"), oldZip, 0600))
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "assets", "unchanged.bin"), unchangedBin, 0600))
	testGit(tt, repo, "add", "assets", "pkg")
	testGit(tt, repo, "commit", "-qm", "add binary assets")

	// Working-tree modifications:
	// 1. Modified PNG (larger dimensions + warm redesign)
	newPNG := makeTestBadgePNG(tt, 96, 96, true)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "assets", "badge.png"), newPNG, 0600))

	// 2. Modified WASM (smaller, differs starting at byte 12)
	newWasm := append([]byte{
		0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00,
		0x01, 0x07, 0x01, 0x60, 0x03, 0x7e, 0x7e, 0x01,
		0x7e, 0x03, 0x02, 0x01, 0x00, 0x07, 0x07, 0x01,
		0x03, 'm', 'u', 'l', 0x00, 0x00, 0x0a, 0x09,
	}, bytes.Repeat([]byte{0x20, 0x00, 0x20, 0x01, 0x6c, 0x0b}, 260)...)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "pkg", "runtime", "engine.wasm"), newWasm, 0600))

	// 3. Deleted ZIP archive
	require.NoError(tt, os.Remove(filepath.Join(repo, "assets", "legacy.zip")))

	// 4. Added untracked PDF
	pdfBytes := append([]byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n1 0 obj\n<< /Type /Catalog >>\nendobj\n"), bytes.Repeat([]byte{0x00, 0x25, 0x45, 0x4f, 0x46}, 40)...)
	require.NoError(tt, os.WriteFile(filepath.Join(repo, "assets", "spec.pdf"), pdfBytes, 0600))

	snap, err := captureWorkingTree(repo)
	require.NoError(tt, err)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open(repo, "Asset refresh", "worktree", snap)
	require.NoError(tt, err)
	return repo, store, r
}

func TestBinaryPlaceholderRealRepoInteractions(tt *testing.T) {
	_, store, r := makeBinaryShowcaseRepo(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.wideViewer.Set(true)

	// 1. Modified PNG: decodes both previews, shows dimensions + size delta + Before/After.
	a.selectFile("assets/badge.png")
	require.True(tt, a.showingBinaryPlaceholder())
	require.True(tt, a.showingCenteredBinaryPlaceholder())
	require.NotNil(tt, a.activeBinary)
	require.True(tt, a.activeBinary.hasBothImagePreviews())
	require.Equal(tt, 64, a.activeBinary.Old.ImageWidth)
	require.Equal(tt, 96, a.activeBinary.New.ImageWidth)
	require.True(tt, a.activeBinary.New.ImagePreview.HasAlpha)

	pngScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, pngScreen, "Binary file · PNG image")
	require.Contains(tt, pngScreen, "Before")
	require.Contains(tt, pngScreen, "After")
	require.Contains(tt, pngScreen, "64 × 64 → 96 × 96 px")
	require.Contains(tt, pngScreen, "Comment on file")
	require.Contains(tt, pngScreen, "comment on file")
	require.NotContains(tt, pngScreen, "j/k hunks")

	// 2. Modified WASM: microchip emblem, size comparison, first byte difference, hex header.
	a.selectFile("pkg/runtime/engine.wasm")
	require.True(tt, a.showingBinaryPlaceholder())
	require.Equal(tt, binaryCatExecutable, a.activeBinary.Category)
	require.Equal(tt, 12, a.activeBinary.FirstDiffOffset)
	require.True(tt, a.activeBinary.DifferInHeader[12])
	require.False(tt, a.activeBinary.DifferInHeader[0])

	wasmScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, wasmScreen, "WebAssembly")
	require.Contains(tt, wasmScreen, "0x000c")
	require.Contains(tt, wasmScreen, "Header bytes")
	require.Contains(tt, wasmScreen, "00 61 73 6d")

	// 3. Lowercase 'c' opens whole-file comment composer on binary files cleanly.
	a.beginComment()
	require.True(tt, a.editing.Peek())
	require.True(tt, a.pending.IsFile())
	require.False(tt, a.showingCenteredBinaryPlaceholder(), "composer above card switches to top-aligned scroll layout")
	a.editor.SetText("Confirm wasm size reduction passes benchmarks.")
	a.saveComment()
	require.False(tt, a.editing.Peek())
	require.Len(tt, a.sections, 2)
	require.NotNil(tt, a.sections[0].Thread)
	require.False(tt, a.showingCenteredBinaryPlaceholder(), "file thread above card keeps top-aligned scroll layout")

	withComment := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, withComment, "Confirm wasm size reduction passes benchmarks.")
	require.Contains(tt, withComment, "Binary file · WebAssembly")

	// 4. Deleted ZIP archive shows Removed header bytes & Deleted status.
	a.selectFile("assets/legacy.zip")
	require.True(tt, a.showingBinaryPlaceholder())
	require.Equal(tt, diffFileStatusDeleted, a.activeBinary.Status)
	zipScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, zipScreen, "ZIP archive")
	require.Contains(tt, zipScreen, "Deleted")
	require.Contains(tt, zipScreen, "Removed header bytes")

	// 5. Added untracked PDF shows PDF 1.7 + SHA-256 + Added status.
	a.selectFile("assets/spec.pdf")
	require.True(tt, a.showingBinaryPlaceholder())
	require.Equal(tt, binaryCatDocument, a.activeBinary.Category)
	require.NotEmpty(tt, a.activeBinary.New.SHA256)
	pdfScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, pdfScreen, "PDF 1.7")
	require.Contains(tt, pdfScreen, "SHA-256")

	// 6. Unchanged binary file opened in All Files mode also shows the binary placeholder.
	a.toggleAllFiles()
	a.selectFile("assets/unchanged.bin")
	require.True(tt, a.showingBinaryPlaceholder())
	require.Equal(tt, diffFileStatusUnchanged, a.activeBinary.Status)
	unchangedScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, unchangedScreen, "Unchanged")
	require.Contains(tt, unchangedScreen, "Header bytes")

	// 7. Marking seen updates button and footer cleanly; j/k does not toast an error.
	a.markSeen()
	require.True(tt, a.isSeen("assets/unchanged.bin"))
	seenScreen := t.RenderToPlainString(a, 118, 34)
	require.Contains(tt, seenScreen, "Unmark seen")
	a.toasts.Clear()
	a.moveCursor(1, false)
	require.Equal(tt, 0, a.toasts.Len())
}

func TestSnapshotAsideBinaryImageModified(tt *testing.T) {
	t.SetTheme(themeLantern)
	_, store, r := makeBinaryShowcaseRepo(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.wideViewer.Set(true)
	a.selectFile("assets/badge.png")
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 118, 34, "Modified transparent PNG with side-by-side Before and After half-block previews in Lantern theme")
}

func TestSnapshotAsideBinaryWasmModified(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	_, store, r := makeBinaryShowcaseRepo(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.wideViewer.Set(true)
	a.selectFile("pkg/runtime/engine.wasm")
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 118, 34, "Modified WebAssembly binary with microchip emblem, size comparison bars, diff offset, and hex header")
}

func TestSnapshotAsideBinaryDiffOnlyWithCommentWashi(tt *testing.T) {
	t.SetTheme(themeWashi)
	store := ReviewStore{Dir: tt.TempDir()}
	r, err := store.Open("/binrepo", "Brand refresh", "worktree", ReviewSnapshot{Diff: binaryDiffFixture, Base: "base", Head: "working-tree"})
	require.NoError(tt, err)
	r, err = store.Publish(r.ID, "agent", []AnnotationInput{
		{Key: "logo-note", Snapshot: r.Current, Path: "logo.png", Side: "file", Kind: "explanation", Body: "New high-DPI logo exported at 2× with transparent padding trimmed."},
	}, true)
	require.NoError(tt, err)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.wideViewer.Set(true)
	a.selectFile("logo.png")
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 118, 30, "Diff-only binary file placeholder with custom landscape emblem below a whole-file comment in Washi light theme")
}

func TestSnapshotAsideBinaryNarrow(tt *testing.T) {
	t.SetTheme(themeLantern)
	_, store, r := makeBinaryShowcaseRepo(tt)
	a := NewAside(store, r, DefaultAsideInitialState())
	a.wideViewer.Set(false)
	a.selectFile("pkg/runtime/engine.wasm")
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 74, 30, "Binary placeholder degrades cleanly on narrow terminals with 8-byte hex rows and wrapped buttons")
}
