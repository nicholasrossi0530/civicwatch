// Package pdftext extracts text from PDFs by shelling out to pdftotext
// (poppler). Manor's minutes are generated PDFs with a real text layer, so
// this works without OCR. Scanned attachments would need OCR (v0.2, the
// ZodiacCorpus pipeline).
package pdftext

import (
	"bytes"
	"fmt"
	"os/exec"
)

// Available reports whether the pdftotext binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("pdftotext")
	return err == nil
}

// ExtractFile returns the text layer of the PDF at path.
func ExtractFile(path string) (string, error) {
	var out, stderr bytes.Buffer
	cmd := exec.Command("pdftotext", "-layout", path, "-")
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("pdftotext: %w: %s", err, stderr.String())
	}
	return out.String(), nil
}
