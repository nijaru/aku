package aku

import (
	"fmt"
	"mime"
	"strings"
)

func normalizeMediaType(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil || mediaType == "" {
		return "", fmt.Errorf("invalid media type %q", value)
	}
	if len(params) > 0 {
		return "", fmt.Errorf("media type %q must not include parameters", value)
	}
	if strings.Contains(mediaType, "*") {
		return "", fmt.Errorf("media type %q must be concrete", value)
	}
	if strings.Count(mediaType, "/") != 1 {
		return "", fmt.Errorf("media type %q must use type/subtype form", value)
	}
	return strings.ToLower(mediaType), nil
}

func normalizeMediaTypes(mediaTypes []string) ([]string, error) {
	if len(mediaTypes) == 0 {
		return nil, nil
	}

	normalized := make([]string, 0, len(mediaTypes))
	for _, value := range mediaTypes {
		mediaType, err := normalizeMediaType(value)
		if err != nil {
			return nil, err
		}
		if mediaType == "" {
			return nil, fmt.Errorf("media type must not be empty")
		}
		if !containsString(normalized, mediaType) {
			normalized = append(normalized, mediaType)
		}
	}
	return normalized, nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
