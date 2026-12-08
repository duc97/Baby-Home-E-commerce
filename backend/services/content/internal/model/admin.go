package model

import (
	"errors"
	"regexp"
	"time"
)

// Kinds of admin errors beyond ErrNotFound and ErrInvalidArgument.
var (
	ErrAlreadyExists      = errors.New("already exists")
	ErrFailedPrecondition = errors.New("failed precondition")
	ErrUnauthenticated    = errors.New("unauthenticated")
)

// Reason is an admin error with a code the admin app switches on; Kind says which transport code it is.
type Reason struct {
	Kind error
	Code string
}

func (r *Reason) Error() string { return r.Code }

// Unwrap lets errors.Is find the Kind.
func (r *Reason) Unwrap() error { return r.Kind }

// The reasons an admin write is refused for.
var (
	ErrSlugTaken         = &Reason{ErrAlreadyExists, "SLUG_TAKEN"}
	ErrVersionConflict   = &Reason{ErrFailedPrecondition, "VERSION_CONFLICT"}
	ErrInvalidTransition = &Reason{ErrInvalidArgument, "INVALID_TRANSITION"}
)

// Statuses of an article, and the moves between them.
const (
	Draft     = "DRAFT"
	Published = "PUBLISHED"
	Archived  = "ARCHIVED"
)

var moves = map[string][]string{Draft: {Published}, Published: {Draft, Archived}, Archived: {Draft}}

// CanMove says whether an article in status from may go to status to.
func CanMove(from, to string) bool {
	for _, t := range moves[from] {
		if t == to {
			return true
		}
	}
	return false
}

const maxSlug = 200 // the column's CHECK; a longer one cannot exist

var slugFormat = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`) // the CHECK of article_translations.slug

// ValidSlug says whether a slug can exist: lowercase ASCII words joined by single hyphens, at most 200 characters.
func ValidSlug(s string) bool { return len(s) <= maxSlug && slugFormat.MatchString(s) }

// Translation is one language of an article.
type Translation struct {
	Title, Slug, Excerpt string
	Blocks               []Block
}

// ArticleEdit is what an update changes; nil and an empty map leave a field as it is. TagIDs, when set, replaces the tags.
type ArticleEdit struct {
	AuthorID     *string
	ReadMinutes  *int32
	TagIDs       *[]string
	Translations map[string]Translation
}

// AdminArticle is an article as the editor sees it. In a list only the vi translation's Title and Slug are filled.
type AdminArticle struct {
	ID, Status, AuthorID string
	Version, ReadMinutes int32
	TagIDs               []string
	Translations         map[string]Translation
	OldSlugs             []LocalizedSlug
	PublishedAt          *time.Time
	UpdatedAt            time.Time
}

// Author is a writer shown on articles; Role is the job title by locale.
type Author struct {
	ID, Name string
	Role     map[string]string
}

// Tag groups articles; Names is the name by locale.
type Tag struct {
	ID, Slug string
	Names    map[string]string
}
