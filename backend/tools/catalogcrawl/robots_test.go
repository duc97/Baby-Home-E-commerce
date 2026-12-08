package main

import (
	"net/url"
	"testing"
)

const robotsTxt = `
# comment
User-agent: Googlebot
Disallow:

User-agent: *
Disallow: /*tab=
Disallow: /search/
Disallow: /khach-hang
Allow: /search/public$
Disallow: /*.pdf$
`

func TestRobotsAllows(t *testing.T) {
	r := parseRobots(robotsTxt, "NhaBeLearningBot")
	for path, want := range map[string]bool{
		"/sua-bot/meiji-800g-27426.html":      true,
		"/sua-bot/meiji-800g.html?tab=review": false, // * wildcard
		"/search/sua":                         false,
		"/search/public":                      true,  // longer Allow wins
		"/search/public/more":                 false, // $ anchors the Allow
		"/khach-hang/don-hang":                false,
		"/huong-dan.pdf":                      false,
		"/huong-dan.pdf.html":                 true, // $ anchors the Disallow
		"/":                                   true,
	} {
		if got := r.allowed(path); got != want {
			t.Errorf("allowed(%q) = %v, want %v", path, got, want)
		}
	}
}

// The crawler must hand rules the query too: "Disallow: /*tab=" lives in the query string.
func TestRobotsTargetIncludesTheQuery(t *testing.T) {
	r := parseRobots(robotsTxt, "NhaBeLearningBot")
	u, err := url.Parse("https://concung.com/sua-bot/meiji-800g-27426.html?tab=review")
	if err != nil {
		t.Fatal(err)
	}
	if r.allowed(robotsTarget(u)) {
		t.Errorf("%s was allowed; the query part was not checked", robotsTarget(u))
	}
}

func TestRobotsUsesOurOwnGroupWhenPresent(t *testing.T) {
	r := parseRobots("User-agent: *\nDisallow: /\n\nUser-agent: NhaBeLearningBot\nDisallow: /private\n", "NhaBeLearningBot")
	if !r.allowed("/sua.html") || r.allowed("/private/x") {
		t.Error("the group naming our bot must replace the * group, not add to it")
	}
}

func TestRobotsWithoutRulesAllowsEverything(t *testing.T) {
	if !parseRobots("", "NhaBeLearningBot").allowed("/anything") {
		t.Error("an empty robots.txt allows everything")
	}
}
