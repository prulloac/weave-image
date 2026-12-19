# BDD: Weave Image Extension

Behavior cases for the `weave-image` subprocess.

**Spec reference:** [weave-image.md](https://github.com/prulloac/weave-docs/blob/main/specs/weave-image.md)
**Go tests:** `main_test.go`

---

## Feature: Capability and Dependency

### Scenario: Capability manifest

- **When** I run `weave-image --describe --json`
- **Then** it returns `weave.extension/v1`
- **And** `asset_types` contains JPEG, PNG, WebP and GIF
- **And** `requires` names `weave >= 0.8.0` only
- **And** human output names `weave-ai >= 0.8.0` as the runtime vision dependency

### Scenario: Missing weave-ai still enriches locally

- **Given** no `weave-ai` on disk
- **When** an image is enriched
- **Then** the response contains local OCR, EXIF and dimensions
- **And** a `MISSING_DEPENDENCY` warning names the missing `weave-ai`
- **And** the response is still valid

### Scenario: Old weave-ai is rejected

- **Given** `weave-ai` reports `v0.7.9`
- **When** an image is enriched
- **Then** vision is skipped
- **And** a `MISSING_DEPENDENCY` warning names the required version

---

## Feature: Local Metadata

### Scenario: Local OCR wins

- **Given** Tesseract returns text and `weave-ai` returns different text
- **When** the image is enriched
- **Then** `inferred_text` is the OCR text
- **And** `text_source` is `ocr`

### Scenario: Vision transcription fills an OCR gap

- **Given** no Tesseract and an AI response containing text
- **When** the image is enriched
- **Then** `inferred_text` is the vision text
- **And** `text_source` is `vision`

### Scenario: EXIF and dimensions

- **Given** a JPEG, PNG or WebP with EXIF
- **When** the image is enriched
- **Then** `attributes.exif` contains the normalized EXIF
- **And** width and height are present
- **And** the same EXIF is sent to `weave-ai`

### Scenario: Images above 20 MiB skip vision with local metadata

- **Given** an image larger than 20 MiB and at most 32 MiB
- **When** the image is enriched
- **Then** vision is skipped with an `IMAGE_TOO_LARGE` warning
- **And** OCR, EXIF and dimensions remain in the response

### Scenario: Magic mismatch warns and unsupported formats fail

- **Given** a `.jpg` whose magic bytes identify PNG
- **When** the image is enriched
- **Then** a `MEDIA_TYPE_MISMATCH` warning is returned and the PNG bytes are processed
- **Given** an unsupported `image/heic` input
- **When** the image is enriched
- **Then** the extension exits `1` with `UNSUPPORTED_IMAGE`

### Scenario: OCR language flag and environment

- **Given** a fake local OCR backend
- **When** the image is enriched with `--ocr-lang fra`
- **Then** Tesseract receives `-l fra`
- **And** `WEAVE_IMAGE_OCR_LANG` is used when no flag is passed

---

## Feature: AI Metadata

### Scenario: AI fills empty fields

- **Given** an image with empty title and description
- **When** `weave-ai` returns a title and description
- **Then** both are returned as inferred values

### Scenario: Local metadata survives AI failure

- **Given** `weave-ai` times out or returns malformed JSON
- **When** the image is enriched
- **Then** local OCR, EXIF and dimensions remain
- **And** warnings describe the failure

### Scenario: Version output

- **When** I run `weave-image --version`
- **Then** it prints the binary version and `weave.extension/v1`
