package app

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/tmc/langchaingo/documentloaders"
)

type ServiceConfig struct {
	ChunkSize       int
	ChunkOverlap    int
	MaxCharsPerText int
	QuizOptionCount int
}

type QuizService struct {
	relationalStore RelationalStorePort
	vectorStore     VectorDBPort
	openAILLM       LLMPort
	claudeCLILLM    LLMPort
	chunkSize       int
	chunkOverlap    int
}

func NewQuizService(
	relationalStore RelationalStorePort,
	vectorStore VectorDBPort,
	openAILLM LLMPort,
	claudeCLILLM LLMPort,
	cfg ServiceConfig,
) *QuizService {
	return &QuizService{
		relationalStore: relationalStore,
		vectorStore:     vectorStore,
		openAILLM:       openAILLM,
		claudeCLILLM:    claudeCLILLM,
		chunkSize:       cfg.ChunkSize,
		chunkOverlap:    cfg.ChunkOverlap,
	}
}

func (s *QuizService) activeProvider() string {
	provider, err := s.relationalStore.GetSetting("llm_provider")
	if err != nil || strings.TrimSpace(provider) == "" {
		return ProviderOpenAI
	}
	return strings.TrimSpace(provider)
}

func (s *QuizService) selectLLM(provider string) LLMPort {
	if provider == ProviderClaudeCLI {
		return s.claudeCLILLM
	}
	return s.openAILLM
}

func (s *QuizService) UploadDocuments(
	ctx context.Context,
	cmd UploadCommand,
) (UploadResult, error) {
	if len(cmd.Files) == 0 {
		return UploadResult{}, fmt.Errorf("keine dateien hochgeladen")
	}

	provider := s.activeProvider()
	llm := s.selectLLM(provider)

	// OpenAI requires both a model and an API key (used by the LLM and by the
	// Chroma embedding function). The Claude CLI uses local OAuth and does not
	// touch the vector store, so neither is required.
	apiKey := strings.TrimSpace(cmd.APIKey)
	if provider == ProviderOpenAI {
		if strings.TrimSpace(cmd.Model) == "" {
			return UploadResult{}, fmt.Errorf("model ist erforderlich")
		}
		if apiKey == "" {
			storedKey, err := s.relationalStore.GetSetting("openai_api_key")
			if err != nil {
				return UploadResult{}, fmt.Errorf("api key konnte nicht geladen werden: %w", err)
			}
			apiKey = strings.TrimSpace(storedKey)
		}
		if apiKey == "" {
			return UploadResult{}, fmt.Errorf("kein openai api key hinterlegt")
		}
	}

	result := UploadResult{
		ProcessedFiles: len(cmd.Files),
		Issues:         make([]UploadIssue, 0),
	}

	addIssue := func(fileName, stage, message string, err error) {
		if err != nil {
			log.Printf(
				"Upload-Verarbeitung fehlgeschlagen (datei=%q, schritt=%s): %v",
				fileName,
				stage,
				err,
			)
		}
		result.Issues = append(result.Issues, UploadIssue{
			File:    fileName,
			Stage:   stage,
			Message: message,
		})
	}

	for _, file := range cmd.Files {
		text, sourceType, err := extractDocumentText(file.Name, file.Content)
		if err != nil {
			result.FailedFiles++
			addIssue(
				file.Name,
				"extract_document_text",
				"Dateiinhalt konnte nicht verarbeitet werden",
				err,
			)
			continue
		}

		chunks := chunkText(text, s.chunkSize, s.chunkOverlap)
		if len(chunks) == 0 {
			result.FailedFiles++
			addIssue(file.Name, "chunk_text", "Es konnten keine Textabschnitte erzeugt werden", nil)
			continue
		}

		vectorChunks := make([]VectorChunk, 0, len(chunks))
		for chunkIndex, chunkText := range chunks {
			prefix := chunkText
			if len(prefix) > 80 {
				prefix = prefix[:80]
			}
			vectorChunks = append(vectorChunks, VectorChunk{
				ID:         hashDocID(file.Name, chunkIndex, prefix),
				SourceName: file.Name,
				ChunkIndex: chunkIndex,
				ChunkText:  chunkText,
			})
		}

		if provider == ProviderOpenAI {
			if err := s.vectorStore.ReplaceChunks(ctx, file.Name, vectorChunks, apiKey); err != nil {
				result.FailedFiles++
				addIssue(
					file.Name,
					"create_embeddings",
					"Embeddings konnten nicht gespeichert werden",
					err,
				)
				continue
			}
		}

		chapterName := strings.TrimSuffix(file.Name, filepath.Ext(file.Name))
		chapterID, err := s.relationalStore.UpsertChapter(chapterName, file.Name, sourceType)
		if err != nil {
			result.FailedFiles++
			addIssue(file.Name, "upsert_chapter", "Kapitel konnte nicht gespeichert werden", err)
			continue
		}

		chapterText := strings.Join(chunks, "\n\n")
		qaPairs, err := llm.GenerateQA(ctx, cmd.Model, apiKey, chapterName, chapterText, 20)
		if err != nil {
			result.FailedFiles++
			addIssue(file.Name, "generate_quiz", "Quizfragen konnten nicht erzeugt werden", err)
			result.TotalChunks += len(chunks)
			continue
		}

		if len(qaPairs) == 0 {
			result.FailedFiles++
			addIssue(file.Name, "generate_quiz", "LLM hat keine gültigen Quizfragen geliefert", nil)
			result.TotalChunks += len(chunks)
			continue
		}

		if err := s.relationalStore.ReplaceQAPairs(chapterID, qaPairs); err != nil {
			result.FailedFiles++
			addIssue(file.Name, "save_quiz", "Quizfragen konnten nicht gespeichert werden", err)
			result.TotalChunks += len(chunks)
			continue
		}

		result.SuccessfulFiles++
		result.GeneratedChapters++
		result.GeneratedPairs += len(qaPairs)
		result.TotalChunks += len(chunks)
	}

	result.ErrorCount = len(result.Issues)
	return result, nil
}

func (s *QuizService) SaveAPIKey(_ context.Context, apiKey string) error {
	trimmed := strings.TrimSpace(apiKey)
	if trimmed == "" {
		return fmt.Errorf("api key darf nicht leer sein")
	}
	return s.relationalStore.SetSetting("openai_api_key", trimmed)
}

func (s *QuizService) IsAPIKeySaved(_ context.Context) (bool, error) {
	key, err := s.relationalStore.GetSetting("openai_api_key")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(key) != "", nil
}

func (s *QuizService) ListChapters(_ context.Context) ([]Chapter, error) {
	return s.relationalStore.ListQuizChapters()
}

func (s *QuizService) GetChapterQuestions(
	_ context.Context,
	chapterID int,
) ([]QuizQuestion, error) {
	return s.relationalStore.GetChapterQuestions(chapterID)
}

func (s *QuizService) ClearAPIKey(_ context.Context) error {
	return s.relationalStore.DeleteSetting("openai_api_key")
}

func (s *QuizService) GetProvider(_ context.Context) (string, error) {
	provider, err := s.relationalStore.GetSetting("llm_provider")
	if err != nil {
		return "", err
	}
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return ProviderOpenAI, nil
	}
	return provider, nil
}

func (s *QuizService) SetProvider(_ context.Context, provider string) error {
	trimmed := strings.TrimSpace(provider)
	if trimmed != ProviderOpenAI && trimmed != ProviderClaudeCLI {
		return fmt.Errorf("unbekannter llm provider: %q", provider)
	}
	return s.relationalStore.SetSetting("llm_provider", trimmed)
}

func (s *QuizService) DeleteChapter(_ context.Context, chapterID int) error {
	return s.relationalStore.DeleteChapter(chapterID)
}

func (s *QuizService) SubmitQuiz(
	_ context.Context,
	chapterID int,
	answers [][]int,
) (QuizEvaluationResult, error) {
	questions, err := s.relationalStore.GetChapterQuestions(chapterID)
	if err != nil {
		return QuizEvaluationResult{}, err
	}

	correctCount := 0
	results := make([]QuizEvaluation, 0, len(questions))

	for idx, question := range questions {
		var userAnswer []int
		if idx < len(answers) {
			userAnswer = answers[idx]
		}

		isCorrect := isAnswerCorrect(userAnswer, question.CorrectOptions)
		if isCorrect {
			correctCount++
		}

		results = append(results, QuizEvaluation{
			Index:         idx + 1,
			Question:      question.Question,
			UserAnswer:    userAnswer,
			CorrectAnswer: question.CorrectOptions,
			IsCorrect:     isCorrect,
			Options:       question.Options,
			QuizType:      question.QuizType,
		})
	}

	return QuizEvaluationResult{
		CorrectCount: correctCount,
		TotalCount:   len(questions),
		Results:      results,
	}, nil
}

func extractPDFText(fileContent []byte) (string, error) {
	loader := documentloaders.NewPDF(bytes.NewReader(fileContent), int64(len(fileContent)))
	docs, err := loader.Load(context.Background())
	if err != nil {
		return "", fmt.Errorf("PDF konnte nicht gelesen werden: %w", err)
	}

	var b strings.Builder
	for _, doc := range docs {
		pageText := strings.TrimSpace(doc.PageContent)
		if pageText == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(pageText)
	}

	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", fmt.Errorf("kein extrahierbarer Text im PDF gefunden")
	}

	return out, nil
}

func extractDocumentText(fileName string, fileContent []byte) (string, string, error) {
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(fileName)))
	if ext == ".pdf" {
		text, err := extractPDFText(fileContent)
		if err != nil {
			return "", "", err
		}
		return text, "pdf", nil
	}

	mimeType := http.DetectContentType(fileContent)
	if strings.HasPrefix(mimeType, "application/pdf") {
		text, err := extractPDFText(fileContent)
		if err != nil {
			return "", "", err
		}
		return text, "pdf", nil
	}

	if isSupportedTextExtension(ext) || isSupportedTextMIME(mimeType) {
		text, err := extractUTF8Text(fileContent)
		if err != nil {
			return "", "", err
		}
		return text, "text", nil
	}

	return "", "", fmt.Errorf("nicht unterstützter dateityp: %s", fileName)
}

func isSupportedTextExtension(ext string) bool {
	switch ext {
	case ".txt",
		".md",
		".markdown",
		".csv",
		".json",
		".xml",
		".html",
		".htm",
		".log",
		".yaml",
		".yml":
		return true
	default:
		return false
	}
}

func isSupportedTextMIME(mimeType string) bool {
	if strings.HasPrefix(mimeType, "text/") {
		return true
	}

	baseType := strings.TrimSpace(strings.SplitN(mimeType, ";", 2)[0])
	switch baseType {
	case "application/json", "application/xml", "application/yaml", "application/x-yaml":
		return true
	default:
		return false
	}
}

func extractUTF8Text(fileContent []byte) (string, error) {
	if len(fileContent) == 0 {
		return "", fmt.Errorf("datei ist leer")
	}

	if !utf8.Valid(fileContent) {
		return "", fmt.Errorf("textdatei ist nicht in UTF-8 kodiert")
	}

	text := strings.TrimSpace(string(fileContent))
	if text == "" {
		return "", fmt.Errorf("kein extrahierbarer Text in der Datei gefunden")
	}

	return text, nil
}

func chunkText(text string, chunkSize, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{}
	}

	var chunks []string
	start := 0
	textLen := len(text)

	for start < textLen {
		end := start + chunkSize
		if end > textLen {
			end = textLen
		}

		chunk := strings.TrimSpace(text[start:end])
		if chunk != "" {
			chunks = append(chunks, chunk)
		}

		if end == textLen {
			break
		}

		start = end - overlap
		if start < 0 {
			start = 0
		}
	}

	return chunks
}

func isAnswerCorrect(userAnswer, correctAnswer []int) bool {
	if len(userAnswer) != len(correctAnswer) {
		return false
	}

	userCopy := append([]int(nil), userAnswer...)
	correctCopy := append([]int(nil), correctAnswer...)
	sort.Ints(userCopy)
	sort.Ints(correctCopy)

	for i, ua := range userCopy {
		if ua != correctCopy[i] {
			return false
		}
	}

	return true
}

func hashDocID(pdfName string, chunkIndex int, chunkPrefix string) string {
	h := sha1.New()
	_, _ = io.WriteString(h, fmt.Sprintf("%s-%d-%s", pdfName, chunkIndex, chunkPrefix))
	return hex.EncodeToString(h.Sum(nil))
}
