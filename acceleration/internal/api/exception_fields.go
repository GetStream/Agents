package api

import (
	"errors"
	"regexp"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
)

// requiredProperty is Huma's text for a property missing from an object, reported at the
// object and not at the property.
var requiredProperty = regexp.MustCompile(`^expected required property (\S+) to be present$`)

// fieldSentences turn Huma's text for a value it refused into a sentence for a person. Huma's
// texts are for a developer and name the rule, not what to change.
var fieldSentences = []struct {
	pattern  *regexp.Regexp
	sentence func(match []string) string
}{
	{regexp.MustCompile(`^expected length >= 1$`), func([]string) string { return "Enter a value." }},
	{regexp.MustCompile(`^expected length <= (\d+)$`), func(m []string) string { return "Use at most " + m[1] + " characters." }},
	{regexp.MustCompile(`^expected length >= (\d+)$`), func(m []string) string { return "Use at least " + m[1] + " characters." }},
	{regexp.MustCompile(`^expected value to be one of "(.*)"$`), func(m []string) string { return "Choose one of: " + m[1] + "." }},
	{regexp.MustCompile(`^expected number <= (\S+)$`), func(m []string) string { return "Use a number no greater than " + m[1] + "." }},
	{regexp.MustCompile(`^expected number >= (\S+)$`), func(m []string) string { return "Use a number no less than " + m[1] + "." }},
	{requiredProperty, func([]string) string { return "Enter a value." }},
	{regexp.MustCompile(`^expected string to match pattern `), func([]string) string { return "Check the format of this value." }},
}

// arrayIndex is an index in a Huma location, such as the [0] of body.skills[0].name.
var arrayIndex = regexp.MustCompile(`\[(\d+)\]`)

// exceptionFields names each field among problems that Huma refused, with the first problem
// Huma reported for it. A problem about the body as a whole names no field.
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

// fieldErrorsOf names each field of errs with the first message for it. An error about the
// request as a whole names no field.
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

// exceptionPath is the key of location in exception_fields: the path of the field in the JSON
// of the request, with an array index as a name (body.skills[0].name is skills.0.name). A query
// parameter keeps its location (query.limit). The body as a whole has no key.
func exceptionPath(location string) (string, bool) {
	path := arrayIndex.ReplaceAllString(location, ".$1")
	if path == "" || path == "body" {
		return "", false
	}
	return strings.TrimPrefix(path, "body."), true
}

// fieldSentence is text as a sentence for a person, when it is one of Huma's texts for a
// refused value, and text itself when it is not.
func fieldSentence(text string) string {
	for _, rule := range fieldSentences {
		if match := rule.pattern.FindStringSubmatch(text); match != nil {
			return rule.sentence(match)
		}
	}
	return text
}
