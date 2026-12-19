package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePNG(t *testing.T, path string) {
	t.Helper()
	value := image.NewRGBA(image.Rect(0, 0, 2, 3))
	value.Set(0, 0, color.RGBA{R: 255, A: 255})
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, value); err != nil {
		t.Fatal(err)
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func invoke(t *testing.T, args []string, input []byte) (int, []byte, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, bytes.NewReader(input), &stdout, &stderr)
	return code, stdout.Bytes(), stderr.String()
}

func enrichmentInput(t *testing.T, root string) []byte {
	t.Helper()
	value := map[string]any{
		"v": "weave.cli/v1", "type": "enrichment_request",
		"doc_id": "photo.png", "doc_path": "photo.png", "bundle_root": root,
		"title": "", "media_type": "image/png", "frontmatter": map[string]any{}, "body": "",
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDescribeJSON(t *testing.T) {
	code, output, stderr := invoke(t, []string{"--describe", "--json"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var value manifest
	if err := json.Unmarshal(output, &value); err != nil {
		t.Fatal(err)
	}
	if value.V != protocolVersion || value.Name != "image" || len(value.AssetTypes) != 4 ||
		len(value.Capabilities) != 3 {
		t.Fatalf("manifest = %+v", value)
	}
	if len(value.Requires) != 1 || value.Requires[0].Name != "weave" || value.Requires[0].MinVersion != "0.8.0" {
		t.Fatalf("requirements = %+v", value.Requires)
	}
}

func TestVisionAndOCRPrecedence(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.png"))
	bin := filepath.Join(t.TempDir(), "bin")
	writeExecutable(t, filepath.Join(bin, "tesseract"), "#!/bin/sh\necho 'Opening hours'\n")
	writeExecutable(t, filepath.Join(root, ".weave", "bin", "weave-ai"), `#!/bin/sh
if [ "$1" = "--version" ]; then echo "weave-ai v0.8.0 (weave.cli/v1)"; exit 0; fi
cat >/dev/null
echo '{"v":"weave.cli/v1","title":"Shop","description":"A storefront","text":"AI text","keywords":["shop","sign"],"provider":"fake","model":"vision-1","confidence":0.9}'
`)
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	code, output, stderr := invoke(t, []string{"enrich"}, enrichmentInput(t, root))
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if response.InferredTitle != "Shop" || response.InferredDescription != "A storefront" {
		t.Fatalf("AI metadata missing: %+v", response)
	}
	if response.InferredText != "Opening hours" || response.InferredTextSource != "ocr" {
		t.Fatalf("OCR precedence broken: %+v", response)
	}
	if len(response.InferredKeywords) != 2 {
		t.Fatalf("keywords = %v", response.InferredKeywords)
	}
	attributes, _ := response.InferredContentMetadata["attributes"].(map[string]any)
	if attributes["width"] != float64(2) || attributes["height"] != float64(3) {
		t.Fatalf("dimensions = %+v", attributes)
	}
	if len(response.Warnings) != 0 {
		t.Fatalf("warnings = %v", response.Warnings)
	}
	if response.CustomMetadata["provider"] != "fake" || response.CustomMetadata["model"] != "vision-1" ||
		response.CustomMetadata["confidence"] != 0.9 || response.CustomMetadata["source"] != "mixed" {
		t.Fatalf("custom metadata = %+v", response.CustomMetadata)
	}
	if _, ok := response.CustomMetadata["timing"]; !ok {
		t.Fatalf("custom metadata missing timing: %+v", response.CustomMetadata)
	}
}

func TestMissingWeaveAIWarnsAndKeepsLocalText(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.png"))
	bin := filepath.Join(t.TempDir(), "bin")
	writeExecutable(t, filepath.Join(bin, "tesseract"), "#!/bin/sh\necho 'Local text'\n")
	t.Setenv("PATH", bin)

	code, output, stderr := invoke(t, []string{"enrich"}, enrichmentInput(t, root))
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if response.InferredText != "Local text" || response.InferredTextSource != "ocr" {
		t.Fatalf("local text missing: %+v", response)
	}
	if len(response.Warnings) == 0 || !strings.Contains(strings.Join(response.Warnings, " "), "weave-ai") {
		t.Fatalf("warnings = %v", response.Warnings)
	}
}

func TestOldWeaveAIWarns(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.png"))
	writeExecutable(t, filepath.Join(root, ".weave", "bin", "weave-ai"), `#!/bin/sh
if [ "$1" = "--version" ]; then echo "weave-ai v0.6.0 (weave.cli/v1)"; exit 0; fi
cat >/dev/null
echo '{"v":"weave.cli/v1"}'
`)
	t.Setenv("PATH", "/usr/bin:/bin")
	code, output, _ := invoke(t, []string{"enrich"}, enrichmentInput(t, root))
	if code != 0 {
		t.Fatal("expected success with warning")
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Warnings) == 0 || !strings.Contains(strings.Join(response.Warnings, " "), "too old") {
		t.Fatalf("warnings = %v", response.Warnings)
	}
}

func TestParseJPEGExif(t *testing.T) {
	tiff := make([]byte, 0, 64)
	tiff = append(tiff, 'I', 'I')
	tiff = binary.LittleEndian.AppendUint16(tiff, 42)
	tiff = binary.LittleEndian.AppendUint32(tiff, 8)
	tiff = binary.LittleEndian.AppendUint16(tiff, 2)
	makeEntry := make([]byte, 12)
	binary.LittleEndian.PutUint16(makeEntry[0:], 0x010F)
	binary.LittleEndian.PutUint16(makeEntry[2:], 2)
	binary.LittleEndian.PutUint32(makeEntry[4:], 6)
	binary.LittleEndian.PutUint32(makeEntry[8:], 38)
	modelEntry := make([]byte, 12)
	binary.LittleEndian.PutUint16(modelEntry[0:], 0x0110)
	binary.LittleEndian.PutUint16(modelEntry[2:], 2)
	binary.LittleEndian.PutUint32(modelEntry[4:], 5)
	binary.LittleEndian.PutUint32(modelEntry[8:], 44)
	tiff = append(tiff, makeEntry...)
	tiff = append(tiff, modelEntry...)
	tiff = binary.LittleEndian.AppendUint32(tiff, 0)
	tiff = append(tiff, []byte("Apple\x00X100\x00")...)

	payload := append([]byte("Exif\x00\x00"), tiff...)
	length := len(payload) + 2
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE1}
	jpeg = binary.BigEndian.AppendUint16(jpeg, uint16(length))
	jpeg = append(jpeg, payload...)
	jpeg = append(jpeg, 0xFF, 0xD9)

	exif := parseJPEGExif(jpeg)
	if exif["Make"] != "Apple" || exif["Model"] != "X100" {
		t.Fatalf("exif = %+v", exif)
	}
}

func TestNonImageIsSkipped(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{
		"v": "weave.cli/v1", "type": "enrichment_request",
		"doc_id": "note.md", "doc_path": "note.md", "bundle_root": root,
		"media_type": "text/markdown",
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	code, output, stderr := invoke(t, nil, input)
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if response.V != cliVersion || response.InferredTitle != "" || len(response.Warnings) != 0 {
		t.Fatalf("response = %+v", response)
	}
}

func TestDirectInvocation(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.png"))
	t.Setenv("PATH", "/usr/bin:/bin")
	code, output, stderr := invoke(t, nil, enrichmentInput(t, root))
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if response.V != cliVersion {
		t.Fatalf("version = %q", response.V)
	}
}

func TestVersionOutput(t *testing.T) {
	original := version
	version = "v9.9.9"
	t.Cleanup(func() { version = original })
	code, output, stderr := invoke(t, []string{"--version"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	if got, want := string(output), "weave-image v9.9.9 (weave.extension/v1)\n"; got != want {
		t.Fatalf("version = %q, want %q", got, want)
	}
}

func TestDescribeHumanMentionsVisionDependency(t *testing.T) {
	code, output, stderr := invoke(t, []string{"--describe"}, nil)
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(string(output), "weave-ai >= 0.8.0") || !strings.Contains(string(output), "EXIF") {
		t.Fatalf("describe output = %q", output)
	}
}

func TestLargeImageSkipsVisionButKeepsLocalMetadata(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.png")
	writePNG(t, path)
	if err := os.Truncate(path, maxImageBytes+1); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	code, output, stderr := invoke(t, []string{"enrich"}, enrichmentInput(t, root))
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	attributes, _ := response.InferredContentMetadata["attributes"].(map[string]any)
	if attributes["width"] != float64(2) || attributes["height"] != float64(3) {
		t.Fatalf("dimensions lost: %+v", attributes)
	}
	joined := strings.Join(response.Warnings, " ")
	if !strings.Contains(joined, "IMAGE_TOO_LARGE") {
		t.Fatalf("warnings = %v", response.Warnings)
	}
}

func TestMagicMismatchWarnsAndUsesDetectedType(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.jpg"))
	request := map[string]any{
		"v": "weave.cli/v1", "type": "enrichment_request",
		"doc_id": "photo.jpg", "doc_path": "photo.jpg", "bundle_root": root,
		"title": "", "media_type": "image/jpeg", "frontmatter": map[string]any{}, "body": "",
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	code, output, stderr := invoke(t, []string{"enrich"}, input)
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	var response enrichmentResponse
	if err := json.Unmarshal(output, &response); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(response.Warnings, " "), "MEDIA_TYPE_MISMATCH: image/jpeg bytes identify image/png") {
		t.Fatalf("warnings = %v", response.Warnings)
	}
	if response.CustomMetadata["vision"] != false {
		t.Fatalf("AI must be skipped for missing weave-ai: %+v", response.CustomMetadata)
	}
}

func TestUnsupportedImageRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "photo.heic"), []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{
		"v": "weave.cli/v1", "type": "enrichment_request",
		"doc_id": "photo.heic", "doc_path": "photo.heic", "bundle_root": root,
		"title": "", "media_type": "image/heic", "frontmatter": map[string]any{}, "body": "",
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	code, _, stderr := invoke(t, []string{"enrich"}, input)
	if code != 1 || !strings.Contains(stderr, "UNSUPPORTED_IMAGE") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestOCRLanguageFlag(t *testing.T) {
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "photo.png"))
	bin := filepath.Join(t.TempDir(), "bin")
	logPath := filepath.Join(t.TempDir(), "ocr-lang.txt")
	writeExecutable(t, filepath.Join(bin, "tesseract"), "#!/bin/sh\nprintf '%s' \"$4\" > \""+logPath+"\"\necho 'Local'\n")
	t.Setenv("PATH", bin)
	code, _, stderr := invoke(t, []string{"enrich", "--ocr-lang", "fra"}, enrichmentInput(t, root))
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fra" {
		t.Fatalf("ocr language = %q, want fra", got)
	}
}

func testTIFFExif() []byte {
	tiff := []byte{'I', 'I'}
	tiff = binary.LittleEndian.AppendUint16(tiff, 42)
	tiff = binary.LittleEndian.AppendUint32(tiff, 8)
	tiff = binary.LittleEndian.AppendUint16(tiff, 1)
	entry := make([]byte, 12)
	binary.LittleEndian.PutUint16(entry[0:], 0x010F)
	binary.LittleEndian.PutUint16(entry[2:], 2)
	binary.LittleEndian.PutUint32(entry[4:], 5)
	binary.LittleEndian.PutUint32(entry[8:], 26)
	tiff = append(tiff, entry...)
	tiff = binary.LittleEndian.AppendUint32(tiff, 0)
	return append(tiff, []byte("Nikon\x00")...)
}

func TestParsePNGAndWebPExif(t *testing.T) {
	payload := testTIFFExif()

	png := append([]byte{}, []byte("\x89PNG\r\n\x1a\n")...)
	chunk := make([]byte, 4)
	binary.BigEndian.PutUint32(chunk, uint32(len(payload)))
	png = append(png, chunk...)
	png = append(png, []byte("eXIf")...)
	png = append(png, payload...)
	png = append(png, make([]byte, 4)...)
	exif := parseImageExif(png, "image/png")
	if exif["Make"] != "Nikon" {
		t.Fatalf("png exif = %+v", exif)
	}

	webp := []byte("RIFF")
	webp = binary.LittleEndian.AppendUint32(webp, uint32(4+8+len(payload)))
	webp = append(webp, []byte("WEBPEXIF")...)
	webp = binary.LittleEndian.AppendUint32(webp, uint32(len(payload)))
	webp = append(webp, payload...)
	if len(payload)%2 == 1 {
		webp = append(webp, 0)
	}
	exif = parseImageExif(webp, "image/webp")
	if exif["Make"] != "Nikon" {
		t.Fatalf("webp exif = %+v", exif)
	}
}
