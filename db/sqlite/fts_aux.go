package sqlite

import (
	"fmt"
	"math"
	"strings"

	"github.com/rroblf01/foundry/v3/internal/query"
)

func (e *selectEngine) evalFTSAux(name string, rawArgs []query.Expr, row evalRow) (any, error) {
	tableName := row.tableName
	if len(rawArgs) > 0 {
		switch arg := rawArgs[0].(type) {
		case query.Column:
			if arg.Name != "" && arg.Table == "" {
				tableName = arg.Name
			}
		case query.Value:
			if text, ok := arg.V.(string); ok && text != "" {
				tableName = text
			}
		}
	}
	if !e.db.isFTS5Table(tableName) {
		return nil, fmt.Errorf("%w: %s() requires an fts5 table", ErrInvalidFormat, strings.ToLower(name))
	}
	index, err := e.ftsIndexFor(tableName)
	if err != nil {
		return nil, err
	}
	docID := row.rowids[lowerKey(tableName)]
	if docID == 0 {
		docID = row.rowids["rowid"]
	}
	active := e.ftsLast[tableName]
	switch name {
	case "BM25":
		if active == nil {
			return float64(0), nil
		}
		weights, err := e.ftsWeights(rawArgs[1:], row, len(index.columns))
		if err != nil {
			return nil, err
		}
		return ftsBM25(index, active, docID, weights), nil
	case "HIGHLIGHT":
		if len(rawArgs) < 4 {
			return nil, fmt.Errorf("%w: highlight expects (table, column, open, close)", ErrInvalidFormat)
		}
		columnIndex, err := e.ftsIntArg(rawArgs[1], row, 0)
		if err != nil {
			return nil, err
		}
		open, err := e.ftsStringArg(rawArgs[2], row, "")
		if err != nil {
			return nil, err
		}
		closeMarker, err := e.ftsStringArg(rawArgs[3], row, "")
		if err != nil {
			return nil, err
		}
		if columnIndex < 0 || columnIndex >= len(index.columns) {
			return nil, fmt.Errorf("%w: highlight column %d out of range", ErrInvalidFormat, columnIndex)
		}
		text := ftsRowText(row, tableName, index.columns[columnIndex])
		if active == nil {
			return text, nil
		}
		return ftsHighlightText(text, index.tokenizer, active, columnIndex, open, closeMarker), nil
	case "SNIPPET":
		if len(rawArgs) < 5 {
			return nil, fmt.Errorf("%w: snippet expects (table, open, close, ellipsis, column[, tokens])", ErrInvalidFormat)
		}
		open, err := e.ftsStringArg(rawArgs[1], row, "")
		if err != nil {
			return nil, err
		}
		closeMarker, err := e.ftsStringArg(rawArgs[2], row, "")
		if err != nil {
			return nil, err
		}
		ellipsis, err := e.ftsStringArg(rawArgs[3], row, "...")
		if err != nil {
			return nil, err
		}
		columnIndex, err := e.ftsIntArg(rawArgs[4], row, -1)
		if err != nil {
			return nil, err
		}
		tokenWindow := 64
		if len(rawArgs) >= 6 {
			value, err := e.ftsIntArg(rawArgs[5], row, 64)
			if err != nil {
				return nil, err
			}
			if value > 0 {
				tokenWindow = value
			}
		}
		if active == nil {
			active = ftsAnd{}
		}
		if columnIndex >= len(index.columns) {
			return nil, fmt.Errorf("%w: snippet column %d out of range", ErrInvalidFormat, columnIndex)
		}
		// Pick the column with the most matches when columnIndex is negative.
		if columnIndex < 0 {
			bestColumn := 0
			bestCount := -1
			for i, column := range index.columns {
				text := ftsRowText(row, tableName, column)
				spans := index.tokenizer.spans(text)
				mask := ftsHighlightMask(active, spanTerms(spans), i)
				count := 0
				for _, marked := range mask {
					if marked {
						count++
					}
				}
				if count > bestCount {
					bestCount = count
					bestColumn = i
				}
			}
			columnIndex = bestColumn
		}
		if len(index.columns) == 0 {
			return "", nil
		}
		text := ftsRowText(row, tableName, index.columns[columnIndex])
		return ftsSnippetText(text, index.tokenizer, active, columnIndex, open, closeMarker, ellipsis, tokenWindow), nil
	}
	return nil, nil
}

func (e *selectEngine) ftsIndexFor(tableName string) (*ftsIndex, error) {
	if e.ftsIndexes == nil {
		e.ftsIndexes = make(map[string]*ftsIndex)
	}
	if index, ok := e.ftsIndexes[tableName]; ok {
		return index, nil
	}
	index, err := e.db.loadFTSIndex(tableName)
	if err != nil {
		return nil, err
	}
	e.ftsIndexes[tableName] = index
	return index, nil
}

func (e *selectEngine) ftsWeights(args []query.Expr, row evalRow, columns int) ([]float64, error) {
	weights := make([]float64, columns)
	for i := range weights {
		weights[i] = 1
	}
	for i, expr := range args {
		if i >= columns {
			break
		}
		value, err := e.eval(expr, row)
		if err != nil {
			return nil, err
		}
		if number, ok := numericValue(value); ok {
			weights[i] = number
		}
	}
	return weights, nil
}

func (e *selectEngine) ftsStringArg(expr query.Expr, row evalRow, fallback string) (string, error) {
	value, err := e.eval(expr, row)
	if err != nil {
		return "", err
	}
	if value == nil {
		return fallback, nil
	}
	if text, ok := value.(string); ok {
		return text, nil
	}
	return fmt.Sprint(value), nil
}

func (e *selectEngine) ftsIntArg(expr query.Expr, row evalRow, fallback int) (int, error) {
	value, err := e.eval(expr, row)
	if err != nil {
		return 0, err
	}
	if value == nil {
		return fallback, nil
	}
	if number, ok := numericValue(value); ok {
		return int(number), nil
	}
	return fallback, nil
}

func ftsRowText(row evalRow, table, column string) string {
	name := lowerKey(column)
	if row.tableName == table {
		if value, ok := row.values[name]; ok {
			if text, ok := value.(string); ok {
				return text
			}
		}
	}
	if value, ok := row.values[lowerKey(table)+"."+name]; ok {
		if text, ok := value.(string); ok {
			return text
		}
	}
	if value, ok := row.values[name]; ok {
		if text, ok := value.(string); ok {
			return text
		}
	}
	return ""
}

func spanTerms(spans []ftsSpan) []string {
	terms := make([]string, len(spans))
	for i, span := range spans {
		terms[i] = span.term
	}
	return terms
}

func ftsHighlightMask(q ftsQuery, tokens []string, column int) []bool {
	mask := make([]bool, len(tokens))
	var visit func(ftsQuery)
	visit = func(current ftsQuery) {
		switch typed := current.(type) {
		case ftsTerm:
			for i, token := range tokens {
				if typed.matches(token) {
					mask[i] = true
				}
			}
		case ftsPhrase:
			for start := 0; start+len(typed.terms) <= len(tokens); start++ {
				matched := true
				for i, term := range typed.terms {
					if tokens[start+i] != term {
						matched = false
						break
					}
				}
				if matched {
					for i := range typed.terms {
						mask[start+i] = true
					}
				}
			}
		case ftsAnd:
			for _, term := range typed.terms {
				visit(term)
			}
		case ftsOr:
			for _, term := range typed.terms {
				visit(term)
			}
		}
	}
	visit(q)
	return mask
}

func ftsApplyMarkers(text string, spans []ftsSpan, mask []bool, open, closeMarker, ellipsis string, windowStart, windowEnd int) string {
	if windowStart < 0 {
		windowStart = 0
	}
	if windowEnd > len(spans) {
		windowEnd = len(spans)
	}
	if windowStart > windowEnd {
		windowStart = windowEnd
	}
	if windowStart >= windowEnd {
		return ""
	}
	startOffset := spans[windowStart].start
	endOffset := spans[windowEnd-1].end
	var builder strings.Builder
	if windowStart > 0 {
		builder.WriteString(ellipsis)
	}
	cursor := startOffset
	for i := windowStart; i < windowEnd; i++ {
		span := spans[i]
		if span.start > cursor {
			builder.WriteString(text[cursor:span.start])
		}
		if mask[i] {
			builder.WriteString(open)
			builder.WriteString(text[span.start:span.end])
			builder.WriteString(closeMarker)
		} else {
			builder.WriteString(text[span.start:span.end])
		}
		cursor = span.end
	}
	if cursor < endOffset {
		builder.WriteString(text[cursor:endOffset])
	}
	if windowEnd < len(spans) {
		builder.WriteString(ellipsis)
	}
	return builder.String()
}

func ftsHighlightText(text string, tokenizer ftsTokenizer, q ftsQuery, column int, open, closeMarker string) string {
	spans := tokenizer.spans(text)
	if len(spans) == 0 {
		return text
	}
	mask := ftsHighlightMask(q, spanTerms(spans), column)
	return ftsApplyMarkers(text, spans, mask, open, closeMarker, "", 0, len(spans))
}

func ftsSnippetText(text string, tokenizer ftsTokenizer, q ftsQuery, column int, open, closeMarker, ellipsis string, window int) string {
	spans := tokenizer.spans(text)
	if len(spans) == 0 {
		return ""
	}
	if window <= 0 {
		window = 64
	}
	mask := ftsHighlightMask(q, spanTerms(spans), column)
	first, last := -1, -1
	for i, marked := range mask {
		if marked {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		first = 0
		last = 0
	}
	needed := last - first + 1
	if needed > window {
		needed = window
	}
	start := first - (window-needed)/2
	if start < 0 {
		start = 0
	}
	if start+window > len(spans) {
		start = len(spans) - window
	}
	if start < 0 {
		start = 0
	}
	end := start + window
	if end > len(spans) {
		end = len(spans)
	}
	return ftsApplyMarkers(text, spans, mask, open, closeMarker, ellipsis, start, end)
}

func collectFTSTerms(q ftsQuery, out *[]ftsTerm) {
	switch typed := q.(type) {
	case ftsTerm:
		*out = append(*out, typed)
	case ftsPhrase:
		for _, term := range typed.terms {
			*out = append(*out, ftsTerm{term: term})
		}
	case ftsAnd:
		for _, term := range typed.terms {
			collectFTSTerms(term, out)
		}
	case ftsOr:
		for _, term := range typed.terms {
			collectFTSTerms(term, out)
		}
	}
}

func ftsBM25(index *ftsIndex, q ftsQuery, docID int64, weights []float64) float64 {
	if index == nil || len(index.docs) == 0 {
		return 0
	}
	doc := index.docs[docID]
	if doc == nil {
		return 0
	}
	var terms []ftsTerm
	collectFTSTerms(q, &terms)
	if len(terms) == 0 {
		return 0
	}
	const k1 = 1.2
	const b = 0.75
	nDocs := float64(len(index.docs))
	weightAt := func(col int) float64 {
		if col >= 0 && col < len(weights) {
			return weights[col]
		}
		return 1
	}
	docLength := 0.0
	totalLength := 0.0
	for _, other := range index.docs {
		length := 0.0
		for column, tokens := range other.fields {
			length += float64(len(tokens)) * weightAt(column)
		}
		totalLength += length
		if other == doc {
			docLength = length
		}
	}
	avgLength := totalLength / nDocs
	if avgLength <= 0 {
		avgLength = 1
	}
	score := 0.0
	for _, term := range terms {
		df := 0.0
		for _, other := range index.docs {
			matched := false
			for _, tokens := range other.fields {
				for _, token := range tokens {
					if term.matches(token) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
			if matched {
				df++
			}
		}
		if df == 0 {
			continue
		}
		tf := 0.0
		for column, tokens := range doc.fields {
			count := 0.0
			for _, token := range tokens {
				if term.matches(token) {
					count++
				}
			}
			tf += count * weightAt(column)
		}
		if tf == 0 {
			continue
		}
		idf := math.Log(1 + (nDocs-df+0.5)/(df+0.5))
		denominator := tf + k1*(1-b+b*docLength/avgLength)
		score += idf * (tf * (k1 + 1)) / denominator
	}
	// SQLite's bm25() returns a negative score so ORDER BY rank ascending puts
	// the most relevant documents first.
	return -score
}
