// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package draft

import (
	"strings"
	"testing"
)

const fixtureCalData = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n"

// ---------------------------------------------------------------------------
// set_calendar — validate
// ---------------------------------------------------------------------------

func TestSetCalendar_ValidateRequiresSummary(t *testing.T) {
	err := PatchOp{Op: "set_calendar", EventStart: "2026-04-25T10:00+08:00", EventEnd: "2026-04-25T11:00+08:00"}.Validate()
	if err == nil || !strings.Contains(err.Error(), "event_summary") {
		t.Errorf("expected event_summary error, got %v", err)
	}
}

func TestSetCalendar_ValidateRequiresStartAndEnd(t *testing.T) {
	err := PatchOp{Op: "set_calendar", EventSummary: "Meeting", EventStart: "2026-04-25T10:00+08:00"}.Validate()
	if err == nil || !strings.Contains(err.Error(), "event_start and event_end") {
		t.Errorf("expected start/end error, got %v", err)
	}
}

func TestSetCalendar_ValidateOK(t *testing.T) {
	err := PatchOp{
		Op:           "set_calendar",
		EventSummary: "Meeting",
		EventStart:   "2026-04-25T10:00+08:00",
		EventEnd:     "2026-04-25T11:00+08:00",
	}.Validate()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// set_calendar — Apply adds text/calendar part when none exists
// ---------------------------------------------------------------------------

func TestSetCalendar_AddsCalendarPartToHTMLDraft(t *testing.T) {
	snapshot := mustParseFixtureDraft(t, `Subject: Meeting
From: Alice <alice@example.com>
To: Bob <bob@example.com>
MIME-Version: 1.0
Content-Type: text/html; charset=UTF-8

<p>Hello</p>`)

	err := Apply(&DraftCtx{FIO: testFIO}, snapshot, Patch{
		Ops: []PatchOp{{
			Op:           "set_calendar",
			EventSummary: "Meeting",
			EventStart:   "2026-04-25T10:00+08:00",
			EventEnd:     "2026-04-25T11:00+08:00",
			CalendarICS:  []byte(fixtureCalData),
		}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	part := findPartByMediaType(snapshot.Body, calendarMediaType)
	if part == nil {
		t.Fatal("text/calendar part not added to draft")
	}
	if string(part.Body) != fixtureCalData {
		t.Errorf("calendar part body mismatch: got %q", part.Body)
	}
}

// ---------------------------------------------------------------------------
// set_calendar — Apply replaces existing text/calendar part
// ---------------------------------------------------------------------------

func TestSetCalendar_ReplacesExistingCalendarPart(t *testing.T) {
	snapshot := mustParseFixtureDraft(t, `Subject: Meeting
From: Alice <alice@example.com>
To: Bob <bob@example.com>
MIME-Version: 1.0
Content-Type: multipart/alternative; boundary="b1"

--b1
Content-Type: text/html; charset=UTF-8

<p>Hello</p>
--b1
Content-Type: text/calendar; charset=UTF-8

BEGIN:VCALENDAR
VERSION:2.0
SUMMARY:OLD
END:VCALENDAR
--b1--`)

	newICS := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nSUMMARY:NEW\r\nEND:VCALENDAR\r\n")
	err := Apply(&DraftCtx{FIO: testFIO}, snapshot, Patch{
		Ops: []PatchOp{{
			Op:           "set_calendar",
			EventSummary: "NEW",
			EventStart:   "2026-04-25T10:00+08:00",
			EventEnd:     "2026-04-25T11:00+08:00",
			CalendarICS:  newICS,
		}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	part := findPartByMediaType(snapshot.Body, calendarMediaType)
	if part == nil {
		t.Fatal("text/calendar part missing")
	}
	if !strings.Contains(string(part.Body), "SUMMARY:NEW") {
		t.Errorf("expected new SUMMARY, got %q", part.Body)
	}
	if strings.Contains(string(part.Body), "SUMMARY:OLD") {
		t.Errorf("old SUMMARY not replaced")
	}
}

// ---------------------------------------------------------------------------
// set_calendar — Apply requires pre-built ICS
// ---------------------------------------------------------------------------

func TestSetCalendar_EmptyICSIsError(t *testing.T) {
	snapshot := mustParseFixtureDraft(t, `Subject: Meeting
From: Alice <alice@example.com>
To: Bob <bob@example.com>
MIME-Version: 1.0
Content-Type: text/html; charset=UTF-8

<p>Hello</p>`)

	err := Apply(&DraftCtx{FIO: testFIO}, snapshot, Patch{
		Ops: []PatchOp{{
			Op:           "set_calendar",
			EventSummary: "Meeting",
			EventStart:   "2026-04-25T10:00+08:00",
			EventEnd:     "2026-04-25T11:00+08:00",
			// CalendarICS intentionally nil — simulates missing pre-process.
		}},
	})
	if err == nil {
		t.Fatal("expected error for missing CalendarICS")
	}
	if !strings.Contains(err.Error(), "ICS data is empty") {
		t.Errorf("unexpected error: %v", err)
	}
}

// ---------------------------------------------------------------------------
// remove_calendar
// ---------------------------------------------------------------------------

func TestRemoveCalendar_StripsCalendarPart(t *testing.T) {
	snapshot := mustParseFixtureDraft(t, `Subject: Meeting
From: Alice <alice@example.com>
To: Bob <bob@example.com>
MIME-Version: 1.0
Content-Type: multipart/alternative; boundary="b1"

--b1
Content-Type: text/html; charset=UTF-8

<p>Hello</p>
--b1
Content-Type: text/calendar; charset=UTF-8

BEGIN:VCALENDAR
END:VCALENDAR
--b1--`)

	err := Apply(&DraftCtx{FIO: testFIO}, snapshot, Patch{
		Ops: []PatchOp{{Op: "remove_calendar"}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if part := findPartByMediaType(snapshot.Body, calendarMediaType); part != nil {
		t.Errorf("text/calendar part should be removed, but still found")
	}
}

func TestRemoveCalendar_NoOpWhenAbsent(t *testing.T) {
	snapshot := mustParseFixtureDraft(t, `Subject: Plain
From: Alice <alice@example.com>
To: Bob <bob@example.com>
MIME-Version: 1.0
Content-Type: text/html; charset=UTF-8

<p>Hello</p>`)

	err := Apply(&DraftCtx{FIO: testFIO}, snapshot, Patch{
		Ops: []PatchOp{{Op: "remove_calendar"}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// Body remains intact.
	if snapshot.Body == nil {
		t.Fatal("body unexpectedly nil")
	}
}

// ---------------------------------------------------------------------------
// Internal MIME helpers (coverage)
// ---------------------------------------------------------------------------

func TestFindPartByMediaType_CaseInsensitive(t *testing.T) {
	root := &Part{
		MediaType: "multipart/mixed",
		Children: []*Part{
			{MediaType: "TEXT/Calendar"},
		},
	}
	got := findPartByMediaType(root, "text/calendar")
	if got == nil {
		t.Fatal("expected to find part despite case mismatch")
	}
}

func TestRemovePartByMediaType_MarksParentDirty(t *testing.T) {
	root := &Part{
		MediaType: "multipart/mixed",
		Children: []*Part{
			{MediaType: "text/calendar"},
			{MediaType: "text/html"},
		},
	}
	removePartByMediaType(root, "text/calendar")
	if len(root.Children) != 1 {
		t.Fatalf("expected 1 remaining child, got %d", len(root.Children))
	}
	if !root.Dirty {
		t.Error("parent not marked dirty after removal")
	}
}

func TestSetCalendarPart_OnNilBodyCreatesLeaf(t *testing.T) {
	snapshot := &DraftSnapshot{}
	setCalendarPart(snapshot, []byte(fixtureCalData))
	if snapshot.Body == nil {
		t.Fatal("body should be created")
	}
	if !strings.EqualFold(snapshot.Body.MediaType, calendarMediaType) {
		t.Errorf("expected %s leaf, got %s", calendarMediaType, snapshot.Body.MediaType)
	}
}
