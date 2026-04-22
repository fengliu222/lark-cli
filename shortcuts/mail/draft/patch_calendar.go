// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package draft

import (
	"fmt"
	"strings"
)

const calendarMediaType = "text/calendar"

// applyCalendarSet installs or replaces the text/calendar MIME part in the
// snapshot. The caller is expected to have pre-built icsData using the
// snapshot's From/To/Cc addresses.
func applyCalendarSet(snapshot *DraftSnapshot, icsData []byte) error {
	if len(icsData) == 0 {
		return fmt.Errorf("set_calendar: ICS data is empty (shortcut layer must pre-build it)")
	}
	setCalendarPart(snapshot, icsData)
	return nil
}

// applyCalendarRemove strips the text/calendar part from the snapshot.
// No-op if no calendar part exists.
func applyCalendarRemove(snapshot *DraftSnapshot) error {
	removeCalendarPart(snapshot)
	return nil
}

func setCalendarPart(snapshot *DraftSnapshot, icsData []byte) {
	if snapshot.Body == nil {
		snapshot.Body = &Part{
			MediaType:   calendarMediaType,
			MediaParams: map[string]string{"charset": "UTF-8"},
			Body:        icsData,
			Dirty:       true,
		}
		return
	}
	if existing := findPartByMediaType(snapshot.Body, calendarMediaType); existing != nil {
		existing.Body = icsData
		existing.Dirty = true
		return
	}
	// No existing calendar part — add alongside body.
	// text/calendar is an independent part, not an alternative representation,
	// so it must live inside multipart/mixed.
	if snapshot.Body.MediaType == "multipart/mixed" {
		// Already a mixed container: append calendar as a peer part.
		snapshot.Body.Children = append(snapshot.Body.Children, &Part{
			MediaType:   calendarMediaType,
			MediaParams: map[string]string{"charset": "UTF-8"},
			Body:        icsData,
			Dirty:       true,
		})
		snapshot.Body.Dirty = true
		return
	}
	// Single leaf or non-mixed multipart (e.g. multipart/alternative,
	// multipart/related): wrap in multipart/mixed so the body and the
	// calendar invitation are independent peers.
	original := *snapshot.Body
	snapshot.Body.MediaType = "multipart/mixed"
	snapshot.Body.MediaParams = nil
	snapshot.Body.Body = nil
	snapshot.Body.Children = []*Part{
		&original,
		{
			MediaType:   calendarMediaType,
			MediaParams: map[string]string{"charset": "UTF-8"},
			Body:        icsData,
			Dirty:       true,
		},
	}
	snapshot.Body.Dirty = true
}

func removeCalendarPart(snapshot *DraftSnapshot) {
	if snapshot.Body == nil {
		return
	}
	removePartByMediaType(snapshot.Body, calendarMediaType)
}

// findPartByMediaType walks the MIME tree and returns the first part with
// the given media type, or nil when not found.
func findPartByMediaType(root *Part, mediaType string) *Part {
	if root == nil {
		return nil
	}
	if strings.EqualFold(root.MediaType, mediaType) {
		return root
	}
	for _, child := range root.Children {
		if found := findPartByMediaType(child, mediaType); found != nil {
			return found
		}
	}
	return nil
}

// removePartByMediaType removes the first part with the given media type from
// the MIME tree. The parent is marked dirty when a removal happens.
func removePartByMediaType(root *Part, mediaType string) {
	if root == nil {
		return
	}
	for i, child := range root.Children {
		if child != nil && strings.EqualFold(child.MediaType, mediaType) {
			root.Children = append(root.Children[:i], root.Children[i+1:]...)
			root.Dirty = true
			return
		}
		removePartByMediaType(child, mediaType)
	}
}
