// Package services implements application services and use cases.
package services

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
)

// PDF page counting errors.
var (
	ErrInvalidPDF      = errors.New("invalid PDF format")
	ErrPageCountFailed = errors.New("failed to extract page count from PDF")
)

// countPDFPagesRegex matches the /Count entry in PDF page tree.
var countPDFPagesRegex = regexp.MustCompile(`/Type\s*/Pages[^>]*/Count\s+(\d+)`)

// CountPDFPages extracts the number of pages from a PDF byte slice.
// It parses the PDF structure to find the /Pages dictionary and reads the /Count value.
// This is a lightweight implementation that avoids external dependencies.
func CountPDFPages(pdfData []byte) (int, error) {
	// Verify PDF header
	if len(pdfData) < 8 || !bytes.HasPrefix(pdfData, []byte("%PDF-")) {
		return 0, ErrInvalidPDF
	}

	// Find /Pages dictionary with /Count
	// The PDF format stores page count in the Pages dictionary as: /Type /Pages ... /Count N
	matches := countPDFPagesRegex.FindAllSubmatch(pdfData, -1)
	if len(matches) == 0 {
		return 0, ErrPageCountFailed
	}

	// Find the highest page count (root Pages node typically has the total)
	maxPages := 0
	for _, match := range matches {
		if len(match) >= 2 {
			count, err := strconv.Atoi(string(match[1]))
			if err == nil && count > maxPages {
				maxPages = count
			}
		}
	}

	if maxPages == 0 {
		return 0, ErrPageCountFailed
	}

	return maxPages, nil
}

// PDFPageInfo contains information about PDF pages.
type PDFPageInfo struct {
	PageCount     int
	ExceedsTarget bool
	TargetPages   int
}

// AnalyzePDFPages analyzes a PDF and returns page information relative to a target.
func AnalyzePDFPages(pdfData []byte, targetPages int) (*PDFPageInfo, error) {
	pageCount, err := CountPDFPages(pdfData)
	if err != nil {
		return nil, err
	}

	return &PDFPageInfo{
		PageCount:     pageCount,
		ExceedsTarget: pageCount > targetPages,
		TargetPages:   targetPages,
	}, nil
}
