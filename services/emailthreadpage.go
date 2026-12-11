package services

import (
	"errors"
	"log/slog"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"
)

// Conversation-aware paging for the folder list.
//
// The folder list renders one row per conversation, while IMAP and the cache
// store one row per message. Paging the messages directly made a conversation
// that crossed a page boundary appear on both pages (and left the page count
// describing messages rather than rows). The functions here page the grouped
// cache instead and fetch older message pages only when the current page does
// not yet hold enough conversations.
//
// What bounds a page: nothing on the server says how many conversations a
// mailbox has, and the cache only holds the newest pages that were actually
// fetched, so `len(cached) < total` means "cached prefix + at least one older
// message", i.e. a next page may exist. `HasMore` is the only page bound the
// list uses; the pager walks forward one message page at a time until it reaches
// the end of the mailbox or the requested conversation page.

// errNoCachedPage reports that the folder has no cached list yet, so the cache
// cannot answer a page and the caller must fetch the newest page first.
var errNoCachedPage = errors.New("no cached page for folder")

// threadRows collapses newest-first summaries to one row per ThreadID. The
// first message of a group is its newest message, which is what the list shows.
func threadRows(emails []EmailSummary) []EmailSummary {
	rows := make([]EmailSummary, 0, len(emails))
	seen := make(map[string]struct{}, len(emails))
	for _, email := range emails {
		id := email.ThreadID
		if id == "" {
			rows = append(rows, email)
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		rows = append(rows, email)
	}
	return rows
}

// threadRange fills in the two conversation fields of a page response: how many
// rows the page carries, and whether the folder holds a next page.
//
// The conversation count is not a page bound: only the messages fetched so far
// are known, so a full page always means older messages exist, and a short page
// means the cache has reached the bottom of the mailbox. The fetch path
// (threadPageOn) confirms the one ambiguous case, a page ending exactly on the
// edge of the cache.
func threadRange(resp *EmailPageResponse, rows []EmailSummary, cachedLen, total, page, pageSize int) {
	page, pageSize = normalizePage(page, pageSize)
	resp.ThreadTotal = len(rows)
	resp.HasMore = len(rows) == pageSize
}

// threadPageResponse answers a conversation page from the merged cache.
//
// cached is what the cache holds for the folder; total is the mailbox's message
// count and only decides whether the rows are the whole conversation list. An
// older message that has not been fetched yet can only MERGE two conversations,
// so the cached rows are never a prefix of the real list: they can be too few
// (not all replies cached) and they can be too many (an unmerged conversation
// takes two rows). Only a complete cache is exact; threadPageOn is the fetch
// path that confirms a partial one.
func threadPageResponse(
	cached []EmailSummary,
	total int,
	uidNext uint32,
	page, pageSize int,
	fromCache bool,
) *EmailPageResponse {
	page, pageSize = normalizePage(page, pageSize)
	rows := threadRows(cached)
	resp := &EmailPageResponse{
		Emails:         paginateSlices(rows, page, pageSize),
		Total:          total,
		CachedRowTotal: len(rows),
		FromCache:      fromCache,
		UIDNext:        uidNext,
	}
	threadRange(resp, resp.Emails, len(cached), total, page, pageSize)
	return resp
}

// threadPageIsReady reports whether the cache can answer this conversation
// page without another IMAP fetch: either the cache holds every message, or the
// rows cached so far already reach the requested page.
//
// The row count is compared with the page boundary, not with a page size. The
// old "one row more than page*pageSize" lookahead refused to answer when the
// cached rows ended exactly on the boundary, which is the normal state between
// fetches, so every flip past page 1 dialled IMAP and re-fetched the same page.
func threadPageIsReady(cached []EmailSummary, total, page, pageSize int) bool {
	page, pageSize = normalizePage(page, pageSize)
	if len(cached) >= total {
		return true
	}
	return len(threadRows(cached)) > (page-1)*pageSize
}

// ListThreadPage returns one page of conversations, newest first. It is the
// folder-list counterpart to ListEmails: the same cache, but one row per
// conversation and a HasMore the pager can use.
func (s *EmailService) ListThreadPage(account EmailAccount, folder string, page, pageSize int) (*EmailPageResponse, error) {
	page, pageSize = normalizePage(page, pageSize)

	cached, err := s.db.LoadEmails(account.ID, folder)
	if err == nil && len(cached) > 0 {
		meta, metaErr := s.db.LoadFolderMeta(account.ID, folder)
		if metaErr == nil && meta.Total > 0 && threadPageIsReady(cached, meta.Total, page, pageSize) {
			// A cached page past the first one is answered by the cache alone.
			// RefreshThreadPage re-fetches the newest page on every call, so going
			// back to an earlier page would drag the mailbox's newest 20 envelopes
			// along on each flip.
			fromCache := page > 1
			return threadPageResponse(cached, meta.Total, meta.UIDNext, page, pageSize, fromCache), nil
		}
	}

	return s.RefreshThreadPage(account, folder, page, pageSize)
}

// ListCachedThreadPage returns a conversation page from the local cache only.
// It never dials IMAP and reports a missing folder-meta row instead, so a caller
// walking backwards through a fetched folder does not re-fetch its newest page.
func (s *EmailService) ListCachedThreadPage(account EmailAccount, folder string, page, pageSize int) (*EmailPageResponse, error) {
	page, pageSize = normalizePage(page, pageSize)

	cached, err := s.db.LoadEmails(account.ID, folder)
	if err != nil {
		return nil, err
	}
	meta, err := s.db.LoadFolderMeta(account.ID, folder)
	if err != nil {
		return nil, err
	}
	if len(cached) == 0 || meta.Total <= 0 {
		return nil, errNoCachedPage
	}
	return threadPageResponse(cached, meta.Total, meta.UIDNext, page, pageSize, true), nil
}

// RefreshThreadPage refreshes the newest page and then fills enough cached
// messages to answer the requested conversation page.
func (s *EmailService) RefreshThreadPage(account EmailAccount, folder string, page, pageSize int) (*EmailPageResponse, error) {
	client, err := connectIMAP(account, 60*time.Second)
	if err != nil {
		return nil, err
	}
	defer client.Logout()

	return s.threadPageOn(client, account, folder, page, pageSize, true)
}

func (s *EmailService) threadPageOn(
	client *imapclient.Client,
	account EmailAccount,
	folder string,
	page, pageSize int,
	refreshNewest bool,
) (*EmailPageResponse, error) {
	page, pageSize = normalizePage(page, pageSize)

	nextPage := 1
	// UIDNEXT from the newest page tells prune which cached rows cannot exist in
	// this UID space. Zero only before the first fetch, which is also the only
	// case where prune is not reached.
	newestUIDNext := uint32(0)
	if refreshNewest {
		// The cache can only page backwards through conversations within the
		// pages it holds, so the newest page is refreshed first: going back to an
		// old mailbox from a cold cache loads page 1, then the page asked for.
		// When the request is page 1 itself there is nothing to do afterwards:
		// listing the newest page past its boundary would cost more fetches for
		// a page that is already complete.
		if newest, err := s.fetchAndCacheMessagePage(client, account, folder, 1, pageSize); err != nil {
			return nil, err
		} else {
			newestUIDNext = newest.UIDNext
		}
		if page <= 1 {
			cached, err := s.db.LoadEmails(account.ID, folder)
			if err != nil {
				return nil, err
			}
			meta, err := s.db.LoadFolderMeta(account.ID, folder)
			if err != nil {
				return nil, err
			}
			return threadPageResponse(cached, meta.Total, meta.UIDNext, page, pageSize, true), nil
		}
		// The rows page 1 just wrote end below the requested page (the request is
		// past it), so the walk starts at the first page the cache does not hold.
		if cached, err := s.db.LoadEmails(account.ID, folder); err == nil && len(cached) >= pageSize {
			nextPage = len(cached)/pageSize + 1
		}
		// Match the message-oriented refresh: drop cached rows the server no
		// longer has before grouping, otherwise a message deleted elsewhere keeps
		// its conversation alive in this list.
		if cached, err := s.db.LoadEmails(account.ID, folder); err == nil && len(cached) > 0 {
			if _, pruneErr := s.pruneStaleCachedEmails(client, account, folder, cached, newestUIDNext); pruneErr != nil {
				slog.Warn("cache: failed to prune stale emails",
					"account", account, "folder", folder, "error", pruneErr)
			}
		}
	}

	attempted := make(map[int]struct{})
	for {
		cached, err := s.db.LoadEmails(account.ID, folder)
		if err != nil {
			return nil, err
		}
		meta, err := s.db.LoadFolderMeta(account.ID, folder)
		if err != nil {
			return nil, err
		}
		// Enough rows below the requested page (or a complete cache): the rows
		// for this page cannot change any more, whatever an older fetch brings.
		if threadPageIsReady(cached, meta.Total, page, pageSize) {
			return threadPageResponse(cached, meta.Total, meta.UIDNext, page, pageSize, false), nil
		}

		// The cache has not reached the requested page yet: fetch the message page
		// right after the cached rows. Older messages can only merge conversations
		// upward, so they can move a row from this page into the previous one; the
		// lookahead keeps one message page of margin for that shift.
		if rows := len(threadRows(cached)); rows > 0 {
			if fromRows := rows/pageSize + 1; fromRows >= nextPage {
				nextPage = fromRows
			}
		}

		totalPages := 1
		if meta.Total > 0 {
			totalPages = (meta.Total + pageSize - 1) / pageSize
		}
		// One page of margin past the requested one, so the request itself can
		// still be answered when older messages shift rows upward.
		if limit := page + 1; limit < totalPages {
			totalPages = limit
		}
		// `attempted` lets the walk past a page that is already cached (a user can
		// jump pages, and the starting point above is only an estimate).
		if nextPage < 1 {
			nextPage = 1
		}
		for {
			if _, ok := attempted[nextPage]; !ok {
				break
			}
			nextPage++
		}
		if nextPage > totalPages {
			return threadPageResponse(cached, meta.Total, meta.UIDNext, page, pageSize, false), nil
		}

		attempted[nextPage] = struct{}{}
		if _, err := s.fetchAndCacheMessagePage(client, account, folder, nextPage, pageSize); err != nil {
			return nil, err
		}
		nextPage++
	}
}
