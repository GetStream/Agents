package api

import (
	"errors"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
)

// requiredProperty matches the text of Huma for a missing property. Huma reports this text at the
// object that has the property.
var requiredProperty = regexp.MustCompile(`^expected required property (\S+) to be present$`)

// fieldSentences change the text of Huma for a refused value into a sentence for a person. The
// text of Huma is for a developer. It states the rule that failed. It does not state the change
// that the person must make.
var fieldSentences = []struct {
	pattern  *regexp.Regexp
	sentence func(match []string) string
}{
	{regexp.MustCompile(`^expected length >= 1$`), func([]string) string { return "Enter a value." }},
	{regexp.MustCompile(`^expected length <= (\d+)$`), func(m []string) string { return "Use " + m[1] + " characters or fewer." }},
	{regexp.MustCompile(`^expected length >= (\d+)$`), func(m []string) string { return "Use " + m[1] + " characters or more." }},
	{regexp.MustCompile(`^expected value to be one of "(.*)"$`), func(m []string) string { return "Choose one of: " + m[1] + "." }},
	{regexp.MustCompile(`^expected number <= (\S+)$`), func(m []string) string { return "Use a number that is " + m[1] + " or lower." }},
	{regexp.MustCompile(`^expected number >= (\S+)$`), func(m []string) string { return "Use a number that is " + m[1] + " or higher." }},
	{requiredProperty, func([]string) string { return "Enter a value." }},
	{regexp.MustCompile(`^expected string to match pattern `), func([]string) string { return "Check the format of this value." }},
}

// arrayIndex is an index in a Huma location, such as the [0] of body.skills[0].name.
var arrayIndex = regexp.MustCompile(`\[(\d+)\]`)

// exceptionFields returns the first problem that Huma reported for each field. A problem about
// the whole body has no field.
func exceptionFields(problems []error) map[string]string {
	fields := map[string]string{}
	for _, problem := range problems {
		var detail *huma.ErrorDetail
		if !errors.As(problem, &detail) {
			continue
		}
		location := detail.Location
		if match := requiredProperty.FindStringSubmatch(detail.Message); match != nil {
			location += "." + match[1]
		}
		path, ok := exceptionPath(location)
		if !ok {
			continue
		}
		if _, seen := fields[path]; !seen {
			fields[path] = fieldSentence(detail.Message)
		}
	}
	return fields
}

// fieldErrorsOf returns the first message for each field of errs. An error about the whole
// request has no field.
func fieldErrorsOf(errs field.Errors) map[string]string {
	fields := map[string]string{}
	for _, item := range errs {
		path, ok := exceptionPath(item.Field)
		if !ok {
			continue
		}
		if _, seen := fields[path]; !seen {
			fields[path] = item.Message
		}
	}
	return fields
}

// exceptionPath returns the key of location in exception_fields. The key is the path of the
// field in the JSON of the request. An array index is a part of the path (body.skills[0].name
// becomes skills.0.name). The key of a query parameter is its location (query.limit). The whole
// body has no key.
func exceptionPath(location string) (string, bool) {
	path := arrayIndex.ReplaceAllString(location, ".$1")
	if path == "" || path == "body" {
		return "", false
	}
	return strings.TrimPrefix(path, "body."), true
}

// fieldSentence returns a sentence for a person when text is one of the texts of Huma for a
// refused value. Otherwise it returns text.
func fieldSentence(text string) string {
	for _, rule := range fieldSentences {
		if match := rule.pattern.FindStringSubmatch(text); match != nil {
			return rule.sentence(match)
		}
	}
	return text
}
