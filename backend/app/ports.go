package app

import "context"

// APIPort is the inbound port used by HTTP handlers.
type APIPort interface {
	UploadDocuments(ctx context.Context, cmd UploadCommand) (UploadResult, error)
	IngestDocuments(ctx context.Context, cmd IngestCommand) (IngestResult, error)
	SaveAPIKey(ctx context.Context, apiKey string) error
	IsAPIKeySaved(ctx context.Context) (bool, error)
	ListChapters(ctx context.Context) ([]Chapter, error)
	ListPDFs(ctx context.Context) ([]StoredPDF, error)
	GetChapterQuestions(ctx context.Context, chapterID int) ([]QuizQuestion, error)
	SubmitQuiz(ctx context.Context, chapterID int, answers [][]int) (QuizEvaluationResult, error)
	DeleteChapter(ctx context.Context, chapterID int) error
	ClearAPIKey(ctx context.Context) error
	SummarizePDFs(ctx context.Context, cmd SummarizePDFCommand) (PDFSummaryResult, error)
}

// RelationalStorePort is the outbound port for relational persistence and app settings.
type RelationalStorePort interface {
	SetSetting(key, value string) error
	GetSetting(key string) (string, error)
	UpsertChapter(title, sourceName, sourceType string) (int, error)
	ReplaceQAPairs(chapterID int, qaPairs []QuizQuestion) error
	ListQuizChapters() ([]Chapter, error)
	GetChapterQuestions(chapterID int) ([]QuizQuestion, error)
	DeleteChapter(chapterID int) error
	DeleteSetting(key string) error
}

// VectorDBPort is the outbound port for vector storage.
type VectorDBPort interface {
	ReplaceChunks(
		ctx context.Context,
		sourceName string,
		chunks []VectorChunk,
		openAIAPIKey string,
	) error
	SearchChunks(
		ctx context.Context,
		sourceName string,
		queries []string,
		openAIAPIKey string,
		limitPerQuery int,
	) ([]VectorChunk, error)
}

// DocumentStorePort is the outbound port for persisted uploaded PDFs.
type DocumentStorePort interface {
	SavePDF(ctx context.Context, fileName string, content []byte) error
	ListPDFs(ctx context.Context) ([]StoredPDF, error)
	LoadPDF(ctx context.Context, fileName string) ([]byte, error)
}

// LLMPort is the outbound port for question generation.
type LLMPort interface {
	GenerateQA(
		ctx context.Context,
		model, apiKey, chapterTitle, contextText string,
		qaCount int,
	) ([]QuizQuestion, error)
	SummarizeDocument(
		ctx context.Context,
		model, apiKey, documentTitle, contextText string,
	) (string, error)
}
