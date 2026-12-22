package handlers

import (
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

const (
	_maxListFieldsBytes = 2048
	_maxListFieldsCount = 64
)

// parseListFields parses the optional ?fields=a,b,c projection parameter strictly
// for HTTP GET list endpoints. Never call from ParseListFilter (which is shared
// with ExportList, Count, Lookup and BatchActionByFilter).
func parseListFields(c *gin.Context) ([]string, bool, error) {
	query, parseErr := url.ParseQuery(c.Request.URL.RawQuery)
	if parseErr != nil {
		for segment := range strings.SplitSeq(c.Request.URL.RawQuery, "&") {
			key, _, _ := strings.Cut(segment, "=")
			if key == "fields" {
				return nil, true, apperror.NewValidation("invalid fields parameter")
			}
		}
	}
	values, present := query["fields"]
	if !present {
		return nil, false, nil
	}
	if len(values) != 1 {
		return nil, true, apperror.NewValidation("invalid fields parameter")
	}
	raw := values[0]
	if raw == "" || len(raw) > _maxListFieldsBytes {
		return nil, true, apperror.NewValidation("invalid fields parameter")
	}
	parts := strings.Split(raw, ",")
	if len(parts) > _maxListFieldsCount {
		return nil, true, apperror.NewValidation("invalid fields parameter")
	}
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if !isPublicFieldKey(part) {
			return nil, true, apperror.NewValidation("invalid fields parameter")
		}
		out = append(out, part)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	return out, true, nil
}

func isPublicFieldKey(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit && ch != '_' {
			return false
		}
	}
	return true
}
