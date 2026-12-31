package extract

import (
	"strings"
)

// ChunkOptions configures structured document chunking with citation spans.
type ChunkOptions struct {
	MaxChars     int    `json:"max_chars,omitempty"`
	OverlapChars int    `json:"overlap_chars,omitempty"`
	DocumentID   string `json:"document_id,omitempty"`
	SourceURL    string `json:"source_url,omitempty"`
}

// DocumentChunk is one overlapping text chunk with byte offset, page, and section metadata.
type DocumentChunk struct {
	Index       int    `json:"index"`
	Total       int    `json:"total"`
	Text        string `json:"text"`
	StartOffset int    `json:"start_offset"`
	EndOffset   int    `json:"end_offset"`
	Page        int    `json:"page"`
	Section     string `json:"section,omitempty"`
}

// ChunkDocument splits a raw document into bounded sentence/paragraph chunks while
// tracking exact byte offsets, form-feed page numbers, and Markdown section headings.
func ChunkDocument(raw string, opts ChunkOptions) []DocumentChunk {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	maxChars := opts.MaxChars
	if maxChars <= 0 {
		maxChars = 600
	}
	overlap := opts.OverlapChars
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= maxChars {
		overlap = maxChars / 4
	}

	type segment struct {
		text    string
		start   int
		end     int
		page    int
		section string
	}

	var segs []segment
	page := 1
	section := ""
	offset := 0
	lines := strings.SplitAfter(raw, "\n")
	for _, line := range lines {
		lineStart := offset
		offset += len(line)
		if strings.Contains(line, "\f") {
			page += strings.Count(line, "\f")
			line = strings.ReplaceAll(line, "\f", "")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			section = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		segs = append(segs, segment{
			text:    trimmed,
			start:   lineStart,
			end:     lineStart + len(line),
			page:    page,
			section: section,
		})
	}

	var chunks []DocumentChunk
	var curText strings.Builder
	curStart := -1
	curEnd := 0
	curPage := 1
	curSection := ""

	flush := func(keepOverlap bool) {
		txt := strings.TrimSpace(curText.String())
		if txt == "" {
			return
		}
		chunks = append(chunks, DocumentChunk{
			Index:       len(chunks) + 1,
			Text:        txt,
			StartOffset: curStart,
			EndOffset:   curEnd,
			Page:        curPage,
			Section:     curSection,
		})
		if keepOverlap && overlap > 0 && len(txt) > overlap {
			tail := txt[len(txt)-overlap:]
			curText.Reset()
			curText.WriteString(tail)
			curStart = curEnd - len(tail)
		} else {
			curText.Reset()
			curStart = -1
		}
	}

	for _, seg := range segs {
		sectionChanged := curStart != -1 && ((seg.section != "" && seg.section != curSection) || seg.page != curPage)
		if sectionChanged {
			flush(false)
		} else if curStart != -1 && curText.Len()+1+len(seg.text) > maxChars {
			flush(true)
		}
		if curStart == -1 {
			curStart = seg.start
			curPage = seg.page
			curSection = seg.section
		} else {
			curText.WriteByte(' ')
		}
		curText.WriteString(seg.text)
		curEnd = seg.end
	}
	flush(false)

	for i := range chunks {
		chunks[i].Total = len(chunks)
	}
	return chunks
}
