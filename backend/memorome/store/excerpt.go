package store

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// ExcerptWindow is the maximum byte length of a search excerpt.
const ExcerptWindow = 300

// ExcerptSpan returns the excerpt and its byte range inside body.
// offsetsText is a synthetic FTS3-style offsets string for the content column
// (column 1): "1 0 <byteStart> <byteLen>". A content-column match produces a
// window that covers those bytes, padded up to ExcerptWindow. No content-column
// match yields the leading window.
func ExcerptSpan(body, offsetsText string) (excerpt string, start, end int) {
	matchStart, matchEnd, ok := contentMatchBounds(offsetsText)
	if !ok {
		return leadingSpan(body)
	}
	start, end = fitWindow(len(body), matchStart, matchEnd, ExcerptWindow)
	start, end = snapRuneBounds(body, start, end)
	if start > matchStart || end < matchEnd {
		start, end = snapRuneBounds(body, matchStart, matchEnd)
		if end-start > ExcerptWindow {
			start, end = fitWindow(len(body), matchStart, matchEnd, ExcerptWindow)
			start, end = snapRuneBounds(body, start, end)
		}
	}
	return body[start:end], start, end
}

func leadingSpan(body string) (string, int, int) {
	end := ExcerptWindow
	if end > len(body) {
		end = len(body)
	}
	_, end = snapRuneBounds(body, 0, end)
	return body[:end], 0, end
}

// highlightMarkers are inserted by FTS5 highlight() and must not occur in page
// bodies. They are stripped when mapping the highlighted column back to body bytes.
const highlightStart = "\x01"
const highlightEnd = "\x02"

// OffsetsFromHighlight maps an FTS5 highlight() of the content column back to
// a content-column offsets string. No markers means the match was not in the body.
func OffsetsFromHighlight(highlighted string) string {
	start, end, ok := highlightBounds(highlighted)
	if !ok {
		return ""
	}
	return strconv.Itoa(1) + " 0 " + strconv.Itoa(start) + " " + strconv.Itoa(end-start)
}

func highlightBounds(highlighted string) (start, end int, ok bool) {
	bodyPos := 0
	start, end = -1, -1
	for i := 0; i < len(highlighted); {
		if strings.HasPrefix(highlighted[i:], highlightStart) {
			if start < 0 {
				start = bodyPos
			}
			i += len(highlightStart)
			continue
		}
		if strings.HasPrefix(highlighted[i:], highlightEnd) {
			end = bodyPos
			i += len(highlightEnd)
			continue
		}
		bodyPos++
		i++
	}
	if start < 0 || end < start {
		return 0, 0, false
	}
	return start, end, true
}

func contentMatchBounds(offsetsText string) (start, end int, ok bool) {
	fields := strings.Fields(offsetsText)
	if len(fields) < 4 {
		return 0, 0, false
	}
	start, end = 0, 0
	found := false
	for i := 0; i+3 < len(fields); i += 4 {
		col, err := strconv.Atoi(fields[i])
		if err != nil || col != 1 {
			continue
		}
		off, err1 := strconv.Atoi(fields[i+2])
		size, err2 := strconv.Atoi(fields[i+3])
		if err1 != nil || err2 != nil || off < 0 || size < 0 {
			continue
		}
		matchEnd := off + size
		if !found || off < start {
			start = off
		}
		if !found || matchEnd > end {
			end = matchEnd
		}
		found = true
	}
	if !found || end < start {
		return 0, 0, false
	}
	return start, end, true
}

func fitWindow(n, matchStart, matchEnd, cap int) (int, int) {
	if matchStart < 0 {
		matchStart = 0
	}
	if matchEnd > n {
		matchEnd = n
	}
	if matchEnd < matchStart {
		matchEnd = matchStart
	}
	if matchEnd-matchStart >= cap {
		end := matchStart + cap
		if end > n {
			end = n
		}
		return matchStart, end
	}
	pad := cap - (matchEnd - matchStart)
	start := matchStart - pad/2
	if start < 0 {
		start = 0
	}
	end := start + cap
	if end > n {
		end = n
		start = end - cap
		if start < 0 {
			start = 0
		}
	}
	if start > matchStart {
		start = matchStart
	}
	if end < matchEnd {
		end = matchEnd
	}
	return start, end
}

func snapRuneBounds(s string, start, end int) (int, int) {
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	if start > end {
		start = end
	}
	for start > 0 && !utf8.RuneStart(s[start]) {
		start--
	}
	for end < len(s) && end > start && !utf8.RuneStart(s[end]) {
		end--
	}
	return start, end
}
