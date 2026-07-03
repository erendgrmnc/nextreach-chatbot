package store

import (
	"context"
	"fmt"

	"nextreach/internal/lead"
)

// KBDocument is one retrieved knowledge-base chunk.
type KBDocument struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

const (
	// kbRankThreshold is the abstention line (plan §5.3): matches ranking
	// below it are treated as "the KB does not know this".
	kbRankThreshold = 0.02
	// kbMaxDocuments bounds how many chunks feed one reply.
	kbMaxDocuments = 2
	// kbTrigramThreshold is the typo/paraphrase-fallback similarity floor
	// (pg_trgm), pinned against the labeled query set in
	// internal/integration/kb_test.go: the weakest should-answer paraphrase
	// scores 0.145, the strongest should-abstain query 0.129.
	kbTrigramThreshold = 0.14
)

// SearchKB runs full-text retrieval over kb_documents in the visitor's
// language with an EN fallback, then a trigram pass for typos before giving
// up. An empty result means the caller must abstain, never guess.
func (s *Store) SearchKB(ctx context.Context, query, language string) ([]KBDocument, error) {
	documents, err := s.searchKBLanguage(ctx, query, language)
	if err != nil {
		return nil, err
	}
	if len(documents) == 0 && language != lead.LanguageEnglish {
		if documents, err = s.searchKBLanguage(ctx, query, lead.LanguageEnglish); err != nil {
			return nil, err
		}
	}
	if len(documents) == 0 {
		if documents, err = s.searchKBTrigram(ctx, query, language); err != nil {
			return nil, err
		}
	}
	return documents, nil
}

func (s *Store) searchKBLanguage(ctx context.Context, query, language string) ([]KBDocument, error) {
	config := "english"
	if language == lead.LanguageTurkish {
		config = "turkish"
	}
	rows, err := s.pool.Query(ctx,
		`SELECT title, content
		   FROM kb_documents, websearch_to_tsquery($1::regconfig, $2) AS tsq
		  WHERE language = $3 AND tsv @@ tsq AND ts_rank(tsv, tsq) >= $4
		  ORDER BY ts_rank(tsv, tsq) DESC LIMIT $5`,
		config, query, language, kbRankThreshold, kbMaxDocuments)
	if err != nil {
		return nil, fmt.Errorf("searching kb (%s): %w", language, err)
	}
	defer rows.Close()
	return scanKBDocuments(rows)
}

// searchKBTrigram catches typo'd queries full-text stemming misses.
func (s *Store) searchKBTrigram(ctx context.Context, query, language string) ([]KBDocument, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT title, content
		   FROM kb_documents
		  WHERE language IN ($1, 'en')
		    AND similarity(title || ' ' || keywords, $2) > $3
		  ORDER BY similarity(title || ' ' || keywords, $2) DESC LIMIT 1`,
		language, query, kbTrigramThreshold)
	if err != nil {
		return nil, fmt.Errorf("kb trigram fallback: %w", err)
	}
	defer rows.Close()
	return scanKBDocuments(rows)
}

func scanKBDocuments(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]KBDocument, error) {
	documents := []KBDocument{}
	for rows.Next() {
		var document KBDocument
		if err := rows.Scan(&document.Title, &document.Content); err != nil {
			return nil, fmt.Errorf("scanning kb document: %w", err)
		}
		documents = append(documents, document)
	}
	return documents, rows.Err()
}
