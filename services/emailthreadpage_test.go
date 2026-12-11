package services

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// oneThreadPerMessage builds n summaries with distinct conversations, newest
// first, starting at UID first.
func oneThreadPerMessage(first uint32, n int) []EmailSummary {
	emails := make([]EmailSummary, 0, n)
	for i := 0; i < n; i++ {
		uid := first + uint32(n-1-i)
		emails = append(emails, EmailSummary{UID: uid, ThreadID: fmt.Sprintf("mid:%d", uid)})
	}
	return emails
}

func TestThreadPageResponsePaginatesConversationsNotMessages(t *testing.T) {
	emails := []EmailSummary{
		{UID: 5, ThreadID: "a", ThreadCount: 3},
		{UID: 4, ThreadID: "a", ThreadCount: 3},
		{UID: 3, ThreadID: "a", ThreadCount: 3},
		{UID: 2, ThreadID: "b", ThreadCount: 1},
		{UID: 1, ThreadID: "c", ThreadCount: 1},
	}

	page1 := threadPageResponse(emails, 5, 6, 1, 2, true)
	if page1.ThreadTotal != 2 {
		t.Fatalf("thread total = %d, want the 2 rows this page carries", page1.ThreadTotal)
	}
	if page1.CachedRowTotal != 3 {
		t.Fatalf("cached row total = %d, want all 3 conversations known to the cache", page1.CachedRowTotal)
	}
	if len(page1.Emails) != 2 || page1.Emails[0].ThreadID != "a" || page1.Emails[1].ThreadID != "b" {
		t.Fatalf("page 1 = %+v, want threads a then b", page1.Emails)
	}
	if page1.Emails[0].UID != 5 {
		t.Fatalf("thread lead UID = %d, want the newest message 5", page1.Emails[0].UID)
	}
	if !page1.HasMore {
		t.Fatal("page 1 of a complete cache with a third row must report more")
	}

	page2 := threadPageResponse(emails, 5, 6, 2, 2, true)
	if len(page2.Emails) != 1 || page2.Emails[0].ThreadID != "c" {
		t.Fatalf("page 2 = %+v, want only thread c", page2.Emails)
	}
	if page2.HasMore {
		t.Fatal("the last page of a complete cache must not report more")
	}
}

func TestThreadPageResponseFullPageOfPartialCacheHasMore(t *testing.T) {
	// The state the folder list sits in after one fetch: 20 cached messages out
	// of a 208-message mailbox, all distinct conversations. The old pager divided
	// the 20 known rows by 20 and drew one page; the mailbox has nine more.
	cached := oneThreadPerMessage(189, 20)

	resp := threadPageResponse(cached, 208, 209, 1, 20, true)
	if len(resp.Emails) != 20 {
		t.Fatalf("page 1 rows = %d, want 20", len(resp.Emails))
	}
	if !resp.HasMore {
		t.Fatal("a full first page of a partially cached mailbox must report a next page")
	}

	// Walking past the cached prefix returns an empty page, which ends the list.
	past := threadPageResponse(cached, 208, 209, 2, 20, true)
	if len(past.Emails) != 0 || past.HasMore {
		t.Fatalf("page 2 of a 20-message cache = %+v, want empty and no more", past)
	}
}

func TestThreadPageResponseShortPageOfPartialCacheIsTheEnd(t *testing.T) {
	// Cached rows below such a page could only pull conversations up, never add
	// one below it, so a short page in a partial cache ends the list.
	cached := oneThreadPerMessage(184, 25)

	resp := threadPageResponse(cached, 208, 209, 2, 20, true)
	if len(resp.Emails) != 5 {
		t.Fatalf("page 2 rows = %d, want 5", len(resp.Emails))
	}
	if resp.HasMore {
		t.Fatal("a short page of a partial cache must not offer another page")
	}
}

func TestThreadPageIsReadyAnswersCachedPagesAtTheBoundary(t *testing.T) {
	// 40 cached messages of a 208-message mailbox: page 2 is fully cached and the
	// rows end exactly on its boundary. The old lookahead demanded a row past the
	// boundary, so every page-2 request dialled IMAP and re-fetched page 1.
	cached := oneThreadPerMessage(169, 40)
	if !threadPageIsReady(cached, 208, 2, 20) {
		t.Fatal("a fully cached page 2 must be answered without a refresh")
	}

	onePage := oneThreadPerMessage(189, 20)
	if threadPageIsReady(onePage, 208, 2, 20) {
		t.Fatal("page 2 is not cached yet and needs a fetch")
	}
	if !threadPageIsReady(onePage, 208, 1, 20) {
		t.Fatal("page 1 is cached")
	}
	if !threadPageIsReady(onePage, 20, 9, 20) {
		t.Fatal("a complete cache is always ready")
	}
	if !threadPageIsReady(onePage, 0, 1, 20) {
		t.Fatal("a missing folder total means the cache holds every message it knows of")
	}
}

func TestThreadRowsKeepsNewestMessagePerConversation(t *testing.T) {
	emails := []EmailSummary{
		{UID: 4, ThreadID: "a"},
		{UID: 3, ThreadID: "a"},
		{UID: 2, ThreadID: ""},
		{UID: 1, ThreadID: ""},
	}
	rows := threadRows(emails)
	if len(rows) != 3 || rows[0].UID != 4 || rows[1].UID != 2 || rows[2].UID != 1 {
		t.Fatalf("threadRows = %+v, want UID 4, 2, 1", rows)
	}
}

// appendTestMessages puts count messages with distinct subjects into INBOX, oldest
// first, so UID n is the n-th message.
func appendTestMessages(t *testing.T, user *imapmemserver.User, count int) {
	t.Helper()
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatalf("Create(INBOX): %v", err)
	}
	for i := 1; i <= count; i++ {
		// Distinct senders and subjects: equal participants plus an equal subject
		// would be one conversation under the weak-subject rule, and the pager
		// tests need one row per message.
		message := fmt.Appendf(nil,
			"From: sender%d@example.com\r\nTo: user@example.com\r\nMessage-ID: <msg-%d@example.com>\r\nSubject: note%d from sender%d\r\n\r\nbody %d",
			i, i, i, i, i,
		)
		if _, err := user.Append("INBOX", bytes.NewReader(message), &imap.AppendOptions{}); err != nil {
			t.Fatalf("Append(%d): %v", i, err)
		}
	}
}

// The reported bug: a mailbox taller than the cache showed only its newest page.
// Walking the conversation pages must keep going until the mailbox is cached.
func TestListThreadPageWalksBackThroughPartialCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, account := startTestIMAP(t, func(user *imapmemserver.User) {
		appendTestMessages(t, user, 45)
	})
	service := NewEmailService()

	page1, err := service.ListThreadPage(account, "INBOX", 1, 20)
	if err != nil {
		t.Fatalf("ListThreadPage(1): %v", err)
	}
	if len(page1.Emails) != 20 || !page1.HasMore {
		t.Fatalf("page 1 = %d rows, has_more=%v; want 20 rows and more", len(page1.Emails), page1.HasMore)
	}

	// Page 2 is not cached yet: the rows end exactly on its first boundary, and
	// an older message may still belong to the conversation at the end of page 1
	// and pull it up. The walk fetches it before answering.
	page2, err := service.ListThreadPage(account, "INBOX", 2, 20)
	if err != nil {
		t.Fatalf("ListThreadPage(2): %v", err)
	}
	if page2.FromCache {
		t.Fatal("page 2 was not cached yet and must be walked in")
	}
	if len(page2.Emails) != 20 || !page2.HasMore {
		t.Fatalf("page 2 = %d rows, has_more=%v; want 20 rows and more", len(page2.Emails), page2.HasMore)
	}
	if page2.Emails[0].UID != page1.Emails[19].UID-1 {
		t.Fatalf("page 1 ends at UID %d but page 2 starts at UID %d", page1.Emails[19].UID, page2.Emails[0].UID)
	}

	page3, err := service.ListThreadPage(account, "INBOX", 3, 20)
	if err != nil {
		t.Fatalf("ListThreadPage(3): %v", err)
	}
	if len(page3.Emails) != 5 || page3.HasMore {
		t.Fatalf("page 3 = %d rows, has_more=%v; want the last 5 rows and no more", len(page3.Emails), page3.HasMore)
	}

	// The cache now holds the whole mailbox: every page is a pure cache read.
	for page := 1; page <= 3; page++ {
		resp, err := service.ListCachedThreadPage(account, "INBOX", page, 20)
		if err != nil {
			t.Fatalf("ListCachedThreadPage(%d): %v", page, err)
		}
		if !resp.FromCache || len(resp.Emails) == 0 {
			t.Fatalf("cached page %d = %+v, want a cached page with rows", page, resp)
		}
	}
}

// The conversation detail must keep working when the newest page's fetch is
// stored without thread decorations: it regroups from the cache.
func TestFetchEmailAfterThreadPageUsesCachedThread(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	_, account := startTestIMAP(t, func(user *imapmemserver.User) {
		appendTestMessages(t, user, 3)
	})
	service := NewEmailService()
	if _, err := service.ListThreadPage(account, "INBOX", 1, 20); err != nil {
		t.Fatalf("ListThreadPage: %v", err)
	}
	detail, err := service.FetchEmail(account, "INBOX", 3)
	if err != nil {
		t.Fatalf("FetchEmail: %v", err)
	}
	if detail.ThreadCount != 0 && detail.ThreadCount != 1 {
		t.Fatalf("single message thread count = %d, want 1", detail.ThreadCount)
	}
}

func TestListCachedThreadPageNeedsFolderMeta(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	service := NewEmailService()
	account := EmailAccount{ID: "cache-only"}

	if err := service.db.SaveEmails(account.ID, "INBOX", oneThreadPerMessage(1, 3)); err != nil {
		t.Fatalf("SaveEmails: %v", err)
	}
	_, err := service.ListCachedThreadPage(account, "INBOX", 1, 20)
	if !errors.Is(err, errNoCachedPage) {
		t.Fatalf("ListCachedThreadPage without folder meta = %v, want errNoCachedPage", err)
	}

	if err := service.db.SaveFolderMeta(account.ID, "INBOX", FolderMeta{Total: 3, UIDNext: 4}); err != nil {
		t.Fatalf("SaveFolderMeta: %v", err)
	}
	resp, err := service.ListCachedThreadPage(account, "INBOX", 1, 20)
	if err != nil {
		t.Fatalf("ListCachedThreadPage: %v", err)
	}
	if len(resp.Emails) != 3 || resp.HasMore || !resp.FromCache {
		t.Fatalf("cached page = %+v, want 3 rows, no more, from cache", resp)
	}
}
