package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"document-quiz-backend/app"
)

var StoredPDFDir = "stored_pdfs"

func initDocumentStore() error {
	return os.MkdirAll(StoredPDFDir, 0o755)
}

type filesystemDocumentStoreAdapter struct{}

func (filesystemDocumentStoreAdapter) SavePDF(
	_ context.Context,
	fileName string,
	content []byte,
) error {
	if strings.TrimSpace(fileName) == "" {
		return fmt.Errorf("dateiname darf nicht leer sein")
	}

	if err := initDocumentStore(); err != nil {
		return err
	}

	cleanName := filepath.Base(fileName)
	if !strings.HasSuffix(strings.ToLower(cleanName), ".pdf") {
		cleanName += ".pdf"
	}

	return os.WriteFile(filepath.Join(StoredPDFDir, cleanName), content, 0o644)
}

func (filesystemDocumentStoreAdapter) ListPDFs(_ context.Context) ([]app.StoredPDF, error) {
	if err := initDocumentStore(); err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(StoredPDFDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []app.StoredPDF{}, nil
		}
		return nil, err
	}

	pdfs := make([]app.StoredPDF, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(filepath.Ext(entry.Name())) != ".pdf" {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			return nil, err
		}

		pdfs = append(pdfs, app.StoredPDF{
			Name:      entry.Name(),
			Size:      info.Size(),
			UpdatedAt: info.ModTime().UTC().Format(time.RFC3339),
		})
	}

	sort.Slice(pdfs, func(i, j int) bool {
		return pdfs[i].Name < pdfs[j].Name
	})

	return pdfs, nil
}

func (filesystemDocumentStoreAdapter) LoadPDF(_ context.Context, fileName string) ([]byte, error) {
	if strings.TrimSpace(fileName) == "" {
		return nil, fmt.Errorf("dateiname darf nicht leer sein")
	}

	cleanName := filepath.Base(fileName)
	content, err := os.ReadFile(filepath.Join(StoredPDFDir, cleanName))
	if err != nil {
		return nil, err
	}

	return content, nil
}
