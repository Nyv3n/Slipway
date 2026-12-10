package service

import (
	"context"
	"sync"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// Download links for the clipboard helper (FR-065): the website asks for one for a file the signed-in
// person may read; the helper redeems it once within DownloadLinkTTL. Links live in memory only
// (a restart simply invalidates them) and the store is bounded.
const (
	DownloadLinkTTL = 60 * time.Second
	// maxDownloadLinks bounds memory: about 200 bytes per link.
	maxDownloadLinks = 1024
)

// DownloadLink is an issued link; Token is shown once.
type DownloadLink struct {
	Token     string
	ExpiresAt time.Time
	File      domain.File
}

type downloadLink struct {
	principal              Principal
	project, version, file string
	expires                time.Time
}

// DownloadLinks issues and redeems single-use download links.
type DownloadLinks struct {
	browse *Browse
	now    func() time.Time

	mu    sync.Mutex
	links map[[32]byte]downloadLink // by token hash
}

// NewDownloadLinks creates the store.
func NewDownloadLinks(browse *Browse, now func() time.Time) *DownloadLinks {
	if now == nil {
		now = time.Now
	}
	return &DownloadLinks{browse: browse, now: now, links: make(map[[32]byte]downloadLink)}
}

// Issue creates a link to one file for a caller who may read it.
func (s *DownloadLinks) Issue(ctx context.Context, p Principal, project, version, file string) (DownloadLink, error) {
	rec, err := s.browse.GetVersion(ctx, p, project, version)
	if err != nil {
		return DownloadLink{}, err
	}
	var f domain.File
	found := false
	for _, rf := range rec.Files {
		if rf.Name == file {
			f, found = rf, true
			break
		}
	}
	if !found {
		return DownloadLink{}, domain.NotFound("File " + file + " does not exist in " + project + " " + version + ".")
	}
	plain, hash, err := auth.NewToken(auth.KindDownload)
	if err != nil {
		return DownloadLink{}, err
	}
	now := s.now()
	l := downloadLink{principal: p, project: project, version: rec.Version.String(), file: file, expires: now.Add(DownloadLinkTTL)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.makeRoom(now); err != nil {
		return DownloadLink{}, err
	}
	s.links[hash] = l
	return DownloadLink{Token: plain, ExpiresAt: l.expires, File: f}, nil
}

// makeRoom drops expired links when the store is full; s.mu must be held. The sweep runs only when
// full, so issuing stays O(1) in the common case.
func (s *DownloadLinks) makeRoom(now time.Time) error {
	if len(s.links) < maxDownloadLinks {
		return nil
	}
	for h, old := range s.links {
		if !now.Before(old.expires) {
			delete(s.links, h)
		}
	}
	if len(s.links) >= maxDownloadLinks {
		return &domain.Error{Code: domain.ProblemRateLimited, Detail: "Too many open download links; try again in a minute."}
	}
	return nil
}

// Redeem uses up a link and opens its file with the rights of the person it was issued to, checked
// again now. Unknown, used and expired links are all "not found".
func (s *DownloadLinks) Redeem(ctx context.Context, token string) (Download, error) {
	hash, err := auth.RequireKind(token, auth.KindDownload)
	if err != nil {
		return Download{}, errLinkGone
	}
	s.mu.Lock()
	l, ok := s.links[hash]
	delete(s.links, hash) // single use, whatever happens next
	s.mu.Unlock()
	if !ok || !s.now().Before(l.expires) {
		return Download{}, errLinkGone
	}
	return s.browse.OpenFile(ctx, l.principal, l.project, l.version, l.file)
}

var errLinkGone = domain.NotFound("This download link is unknown, used or expired; copy the file again on the website.")
