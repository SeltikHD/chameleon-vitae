package services

import (
	"testing"
)

func TestCountPDFPages(t *testing.T) {
	tests := []struct {
		name      string
		pdfData   []byte
		wantPages int
		wantErr   error
	}{
		{
			name:    "invalid PDF - empty",
			pdfData: []byte{},
			wantErr: ErrInvalidPDF,
		},
		{
			name:    "invalid PDF - wrong header",
			pdfData: []byte("not a pdf file"),
			wantErr: ErrInvalidPDF,
		},
		{
			name:    "invalid PDF - no pages",
			pdfData: []byte("%PDF-1.4\nsome content without pages"),
			wantErr: ErrPageCountFailed,
		},
		{
			name:      "valid PDF - 1 page",
			pdfData:   []byte("%PDF-1.4\n/Type /Pages /Count 1 >>"),
			wantPages: 1,
		},
		{
			name:      "valid PDF - 2 pages",
			pdfData:   []byte("%PDF-1.4\n/Type /Pages /Count 2 >>"),
			wantPages: 2,
		},
		{
			name:      "valid PDF - multiple Pages entries (takes highest)",
			pdfData:   []byte("%PDF-1.4\n/Type /Pages /Count 1 >>\n/Type /Pages /Count 3 >>"),
			wantPages: 3,
		},
		{
			name:      "valid PDF - with whitespace variations",
			pdfData:   []byte("%PDF-1.7\n/Type  /Pages  /Kids [] /Count  2 >>"),
			wantPages: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotPages, err := CountPDFPages(tt.pdfData)

			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("CountPDFPages() error = %v, wantErr = %v", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Errorf("CountPDFPages() unexpected error = %v", err)
				return
			}

			if gotPages != tt.wantPages {
				t.Errorf("CountPDFPages() = %d, want %d", gotPages, tt.wantPages)
			}
		})
	}
}

func TestAnalyzePDFPages(t *testing.T) {
	tests := []struct {
		name          string
		pdfData       []byte
		targetPages   int
		wantExceeds   bool
		wantPageCount int
		wantErr       bool
	}{
		{
			name:          "1 page PDF with target 1 - does not exceed",
			pdfData:       []byte("%PDF-1.4\n/Type /Pages /Count 1 >>"),
			targetPages:   1,
			wantExceeds:   false,
			wantPageCount: 1,
		},
		{
			name:          "2 page PDF with target 1 - exceeds",
			pdfData:       []byte("%PDF-1.4\n/Type /Pages /Count 2 >>"),
			targetPages:   1,
			wantExceeds:   true,
			wantPageCount: 2,
		},
		{
			name:          "2 page PDF with target 2 - does not exceed",
			pdfData:       []byte("%PDF-1.4\n/Type /Pages /Count 2 >>"),
			targetPages:   2,
			wantExceeds:   false,
			wantPageCount: 2,
		},
		{
			name:          "3 page PDF with target 2 - exceeds",
			pdfData:       []byte("%PDF-1.4\n/Type /Pages /Count 3 >>"),
			targetPages:   2,
			wantExceeds:   true,
			wantPageCount: 3,
		},
		{
			name:        "invalid PDF",
			pdfData:     []byte("not a pdf"),
			targetPages: 1,
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := AnalyzePDFPages(tt.pdfData, tt.targetPages)

			if tt.wantErr {
				if err == nil {
					t.Errorf("AnalyzePDFPages() expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Errorf("AnalyzePDFPages() unexpected error = %v", err)
				return
			}

			if info.PageCount != tt.wantPageCount {
				t.Errorf("PageCount = %d, want %d", info.PageCount, tt.wantPageCount)
			}

			if info.ExceedsTarget != tt.wantExceeds {
				t.Errorf("ExceedsTarget = %v, want %v", info.ExceedsTarget, tt.wantExceeds)
			}

			if info.TargetPages != tt.targetPages {
				t.Errorf("TargetPages = %d, want %d", info.TargetPages, tt.targetPages)
			}
		})
	}
}
