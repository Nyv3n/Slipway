package domain

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Project listing limits.
const (
	DefaultProjectPage = 30  // projects per page when no limit is given
	MaxProjectPage     = 100 // largest page a caller may ask for
	MaxProjectQuery    = 100 // characters of search text
	MaxPins            = 50  // pins per person
)

// Rule names of the project listing and pins.
const (
	RuleProjectsQuery      = "projects.query"
	RuleProjectsVisibility = "projects.visibility"
	RuleProjectsSort       = "projects.sort"
	RuleProjectsMine       = "projects.mine"
	RuleProjectsPinned     = "projects.pinned"
	RulePinsLimit          = "pins.limit"
	RuleAccessPerson       = "access.person"
	rulePageLimit          = "page.limit"
	rulePageCursor         = "page.cursor"
)

// ProjectSort is an order of the project list.
type ProjectSort string

// Project list orders.
const (
	SortReleased ProjectSort = "released" // latest release first, unreleased last (newest created first)
	SortName     ProjectSort = "name"     // A–Z
	SortCreated  ProjectSort = "created"  // newest created first
)

// Pinned selections of the project list (signed-in people only).
const (
	PinnedOnly    = "only"    // the person's pins, in pin order, unpaged
	PinnedExclude = "exclude" // everything except the person's pins
)

// ProjectListQuery is a project listing request as callers give it.
type ProjectListQuery struct {
	Query      string      // searched in name, display name and description
	Visibility string      // internal, private or empty for any
	Mine       bool        // only projects where the caller's person has a role
	Prerelease bool        // only projects whose newest version is a pre-release
	Sort       ProjectSort // empty means SortReleased
	Pinned     string      // PinnedOnly, PinnedExclude or empty
	Limit      int         // 0 means DefaultProjectPage
	Cursor     string      // next_cursor of the previous page
}

// Normalize trims and defaults q and checks every field against its rule.
func (q ProjectListQuery) Normalize() (ProjectListQuery, error) {
	q.Query = strings.TrimSpace(q.Query)
	if n := utf8.RuneCountInString(q.Query); n > MaxProjectQuery {
		return q, Invalid(ProblemInvalidInput, RuleProjectsQuery, "q", q.Query,
			"The search text has "+strconv.Itoa(n)+" characters; use at most "+strconv.Itoa(MaxProjectQuery)+
				", e.g. a distinctive part of the name such as q=arena.")
	}
	switch q.Visibility {
	case "", string(VisibilityInternal), string(VisibilityPrivate):
	default:
		return q, Invalid(ProblemInvalidInput, RuleProjectsVisibility, "visibility", q.Visibility,
			`visibility "`+q.Visibility+`" is not one of internal, private; e.g. visibility=private.`)
	}
	switch q.Sort {
	case "":
		q.Sort = SortReleased
	case SortReleased, SortName, SortCreated:
	default:
		return q, Invalid(ProblemInvalidInput, RuleProjectsSort, "sort", string(q.Sort),
			`sort "`+string(q.Sort)+`" is not one of released, name, created; e.g. sort=released.`)
	}
	switch q.Pinned {
	case "", PinnedOnly, PinnedExclude:
	default:
		return q, Invalid(ProblemInvalidInput, RuleProjectsPinned, "pinned", q.Pinned,
			`pinned "`+q.Pinned+`" is not one of only, exclude; e.g. pinned=only.`)
	}
	switch {
	case q.Limit == 0:
		q.Limit = DefaultProjectPage
	case q.Limit < 1 || q.Limit > MaxProjectPage:
		return q, Invalid(ProblemInvalidInput, rulePageLimit, "limit", strconv.Itoa(q.Limit),
			"limit must be between 1 and "+strconv.Itoa(MaxProjectPage)+"; e.g. limit=30.")
	}
	return q, nil
}

// ProjectCursor is the position after the last project of a page, in the keys of its order.
type ProjectCursor struct {
	Sort       ProjectSort `json:"s"`
	ReleasedAt *int64      `json:"r,omitempty"` // Unix ms of the latest release; nil for none
	CreatedAt  int64       `json:"c,omitempty"`
	Name       string      `json:"n,omitempty"`
	ID         int64       `json:"id"`
}

// Encode returns the opaque cursor text.
func (c ProjectCursor) Encode() string {
	b, _ := json.Marshal(c) // fixed struct of strings and numbers: cannot fail
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeProjectCursor parses a cursor made for the order sort.
func DecodeProjectCursor(s string, sort ProjectSort) (ProjectCursor, error) {
	var c ProjectCursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.Sort != sort || c.ID <= 0 {
		return ProjectCursor{}, Invalid(ProblemInvalidInput, rulePageCursor, "cursor", s,
			"cursor must be the next_cursor of a previous page with the same sort ("+string(sort)+
				"); start again without a cursor.")
	}
	return c, nil
}

// ProjectFilter is a checked listing query as the storage layer applies it.
type ProjectFilter struct {
	Query          string
	Visibility     Visibility // empty for any
	MemberOf       int64      // account id for "my projects"; 0 = no filter
	Prerelease     bool
	Sort           ProjectSort
	Pinned         string // PinnedOnly, PinnedExclude or empty
	PinsOf         int64  // account whose pins mark items and drive Pinned; 0 = no pins
	IncludeTrashed bool   // admins only (REST include=trashed)
	After          *ProjectCursor
	Limit          int // rows to return (the service asks for one more to detect a next page)
}

// ProjectListItem is a project of the list with what the list sorts and shows.
type ProjectListItem struct {
	ProjectSummary
	ReleasedAt *int64 // Unix ms of the latest release; nil for none
	Pinned     bool   // pinned by PinsOf
}

// CursorAfter returns the cursor positioned after it in the order sort.
func (it ProjectListItem) CursorAfter(sort ProjectSort) ProjectCursor {
	c := ProjectCursor{Sort: sort, ID: it.ID}
	switch sort {
	case SortName:
		c.Name = it.Name
	case SortCreated:
		c.CreatedAt = it.CreatedAt.UnixMilli()
	default:
		c.ReleasedAt, c.CreatedAt = it.ReleasedAt, it.CreatedAt.UnixMilli()
	}
	return c
}
