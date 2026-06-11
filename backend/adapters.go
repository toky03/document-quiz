package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"document-quiz-backend/app"

	chroma "github.com/amikos-tech/chroma-go/pkg/api/v2"
	chromaembeddings "github.com/amikos-tech/chroma-go/pkg/embeddings"
	chromaopenai "github.com/amikos-tech/chroma-go/pkg/embeddings/openai"
)

type sqliteRelationalStoreAdapter struct{}

func (sqliteRelationalStoreAdapter) SetSetting(key, value string) error {
	return setSetting(key, value)
}

func (sqliteRelationalStoreAdapter) GetSetting(key string) (string, error) {
	return getSetting(key)
}

func (sqliteRelationalStoreAdapter) DeleteSetting(key string) error {
	return deleteSetting(key)
}

func (sqliteRelationalStoreAdapter) UpsertChapter(
	title, sourceName, sourceType string,
) (int, error) {
	return upsertChapter(title, sourceName, sourceType)
}

func (sqliteRelationalStoreAdapter) ReplaceQAPairs(
	chapterID int,
	qaPairs []app.QuizQuestion,
) error {
	converted := make([]QuizQuestion, 0, len(qaPairs))
	for _, q := range qaPairs {
		converted = append(converted, QuizQuestion{
			Question:       q.Question,
			QuizType:       q.QuizType,
			Options:        append([]string(nil), q.Options...),
			CorrectOptions: append([]int(nil), q.CorrectOptions...),
			Answer:         q.Answer,
		})
	}
	return replaceQAPairs(chapterID, converted)
}

func (sqliteRelationalStoreAdapter) ListQuizChapters() ([]app.Chapter, error) {
	chapters, err := listQuizChapters()
	if err != nil {
		return nil, err
	}
	converted := make([]app.Chapter, 0, len(chapters))
	for _, ch := range chapters {
		converted = append(converted, app.Chapter{
			ID:         ch.ID,
			Title:      ch.Title,
			SourceName: ch.SourceName,
			SourceType: ch.SourceType,
			CreatedAt:  ch.CreatedAt,
			QACount:    ch.QACount,
		})
	}
	return converted, nil
}

func (sqliteRelationalStoreAdapter) GetChapterQuestions(chapterID int) ([]app.QuizQuestion, error) {
	questions, err := getChapterQuestions(chapterID)
	if err != nil {
		return nil, err
	}
	converted := make([]app.QuizQuestion, 0, len(questions))
	for _, q := range questions {
		converted = append(converted, app.QuizQuestion{
			Question:       q.Question,
			QuizType:       q.QuizType,
			Options:        append([]string(nil), q.Options...),
			CorrectOptions: append([]int(nil), q.CorrectOptions...),
			Answer:         q.Answer,
		})
	}
	return converted, nil
}

func (sqliteRelationalStoreAdapter) DeleteChapter(chapterID int) error {
	return deleteChapter(chapterID)
}

type chromaVectorStoreAdapter struct{}

func (chromaVectorStoreAdapter) ReplaceChunks(
	_ context.Context,
	sourceName string,
	chunks []app.VectorChunk,
	openAIAPIKey string,
) error {
	converted := make([]VectorChunk, 0, len(chunks))
	for _, c := range chunks {
		converted = append(converted, VectorChunk{
			ID:         c.ID,
			SourceName: c.SourceName,
			ChunkIndex: c.ChunkIndex,
			ChunkText:  c.ChunkText,
		})
	}
	return replaceVectorChunks(sourceName, converted, openAIAPIKey)
}

func (chromaVectorStoreAdapter) SearchChunks(
	ctx context.Context,
	sourceName string,
	queries []string,
	openAIAPIKey string,
	limitPerQuery int,
) ([]app.VectorChunk, error) {
	if limitPerQuery <= 0 {
		limitPerQuery = 3
	}

	embedder, err := chromaopenai.NewOpenAIEmbeddingFunction(
		openAIAPIKey,
		chromaopenai.WithModel(chromaopenai.TextEmbedding3Small),
	)
	if err != nil {
		return nil, err
	}

	client, err := chroma.NewHTTPClient(chroma.WithBaseURL(getChromaURL()))
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()

	collection, err := client.GetOrCreateCollection(
		ctx,
		CollectionName,
		chroma.WithEmbeddingFunctionCreate(embedder),
		chroma.WithHNSWSpaceCreate(chromaembeddings.COSINE),
	)
	if err != nil {
		return nil, fmt.Errorf("chroma Collection konnte nicht geladen werden: %w", err)
	}
	defer func() { _ = collection.Close() }()

	seen := map[string]struct{}{}
	chunks := make([]app.VectorChunk, 0)
	for _, query := range queries {
		trimmed := strings.TrimSpace(query)
		if trimmed == "" {
			continue
		}

		results, err := collection.Query(
			ctx,
			chroma.WithQueryTexts(trimmed),
			chroma.WithNResults(limitPerQuery),
			chroma.WithWhere(chroma.EqString("source_name", sourceName)),
			chroma.WithInclude(chroma.IncludeDocuments, chroma.IncludeMetadatas),
		)
		if err != nil {
			return nil, fmt.Errorf("chroma Query fehlgeschlagen: %w", err)
		}

		docGroups := results.GetDocumentsGroups()
		metaGroups := results.GetMetadatasGroups()
		for groupIndex, docs := range docGroups {
			var metadatas chroma.DocumentMetadatas
			if groupIndex < len(metaGroups) {
				metadatas = metaGroups[groupIndex]
			}

			for itemIndex, doc := range docs {
				chunkText := strings.TrimSpace(doc.ContentString())
				if chunkText == "" {
					continue
				}

				chunkKey := chunkText
				chunkIndex := -1
				if itemIndex < len(metadatas) && metadatas[itemIndex] != nil {
					if value, ok := metadatas[itemIndex].GetString("chunk_id"); ok && value != "" {
						chunkKey = value
					}
					if value, ok := metadatas[itemIndex].GetInt("chunk_index"); ok {
						chunkIndex = int(value)
					}
				}

				if _, exists := seen[chunkKey]; exists {
					continue
				}
				seen[chunkKey] = struct{}{}

				chunks = append(chunks, app.VectorChunk{
					SourceName: sourceName,
					ChunkIndex: chunkIndex,
					ChunkText:  chunkText,
				})
			}
		}
	}

	sort.SliceStable(chunks, func(i, j int) bool {
		left := chunks[i].ChunkIndex
		right := chunks[j].ChunkIndex
		if left < 0 && right < 0 {
			return chunks[i].ChunkText < chunks[j].ChunkText
		}
		if left < 0 {
			return false
		}
		if right < 0 {
			return true
		}
		if left == right {
			return chunks[i].ChunkText < chunks[j].ChunkText
		}
		return left < right
	})

	return chunks, nil
}
