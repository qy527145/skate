package ruleset

import "regexp"

var regexCache = map[string]*regexp.Regexp{}
var badRegex = map[string]bool{}

func regexpCompile(pattern string) (*regexp.Regexp, error) {
	if re, ok := regexCache[pattern]; ok {
		return re, nil
	}
	if badRegex[pattern] {
		return nil, errBadRegex
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		badRegex[pattern] = true
		return nil, err
	}
	regexCache[pattern] = re
	return re, nil
}

type regexError struct{}

func (regexError) Error() string { return "invalid regex" }

var errBadRegex = regexError{}
