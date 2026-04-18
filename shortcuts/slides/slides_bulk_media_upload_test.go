// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package slides

import (
	"os"
	"strings"
	"testing"

	"github.com/larksuite/cli/internal/cmdutil"
	"github.com/larksuite/cli/internal/httpmock"
)

func TestSlidesBulkMediaUploadWithAssetRoot(t *testing.T) {
	dir := t.TempDir()
	withSlidesTestWorkingDir(t, dir)
	if err := os.Mkdir("assets", 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile("assets/cover.png", []byte("cover"), 0o644); err != nil {
		t.Fatalf("write cover: %v", err)
	}
	if err := os.WriteFile("assets/chart.png", []byte("chart"), 0o644); err != nil {
		t.Fatalf("write chart: %v", err)
	}

	f, stdout, _, reg := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	uploadStub1 := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/drive/v1/medias/upload_all",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"file_token": "tok_cover"}},
	}
	uploadStub2 := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/drive/v1/medias/upload_all",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"file_token": "tok_chart"}},
	}
	reg.Register(uploadStub1)
	reg.Register(uploadStub2)

	err := runSlidesShortcut(t, f, stdout, SlidesBulkMediaUpload, []string{
		"+bulk-media-upload",
		"--presentation", "pres_bulk",
		"--asset-root", "assets",
		"--files", "cover.png",
		"--files", "chart.png",
		"--as", "user",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data := decodeShortcutData(t, stdout)
	if data["presentation_id"] != "pres_bulk" {
		t.Fatalf("presentation_id = %v, want pres_bulk", data["presentation_id"])
	}
	if data["uploaded_count"] != float64(2) {
		t.Fatalf("uploaded_count = %v, want 2", data["uploaded_count"])
	}

	fileTokens, ok := data["file_tokens"].(map[string]interface{})
	if !ok {
		t.Fatalf("file_tokens = %#v, want map", data["file_tokens"])
	}
	if fileTokens["cover.png"] != "tok_cover" || fileTokens["chart.png"] != "tok_chart" {
		t.Fatalf("file_tokens = %#v, want cover/chart tokens", fileTokens)
	}

	for _, stub := range []*httpmock.Stub{uploadStub1, uploadStub2} {
		body := decodeMultipartBody(t, stub)
		if got := body.Fields["parent_node"]; got != "pres_bulk" {
			t.Fatalf("parent_node = %q, want pres_bulk", got)
		}
	}
}

func TestSlidesBulkMediaUploadRejectsDuplicateFileNames(t *testing.T) {
	dir := t.TempDir()
	withSlidesTestWorkingDir(t, dir)
	if err := os.MkdirAll("a", 0o755); err != nil {
		t.Fatalf("mkdir a: %v", err)
	}
	if err := os.MkdirAll("b", 0o755); err != nil {
		t.Fatalf("mkdir b: %v", err)
	}
	if err := os.WriteFile("a/shared.png", []byte("a"), 0o644); err != nil {
		t.Fatalf("write a/shared.png: %v", err)
	}
	if err := os.WriteFile("b/shared.png", []byte("b"), 0o644); err != nil {
		t.Fatalf("write b/shared.png: %v", err)
	}

	f, stdout, _, _ := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	err := runSlidesShortcut(t, f, stdout, SlidesBulkMediaUpload, []string{
		"+bulk-media-upload",
		"--presentation", "pres_bulk",
		"--files", "a/shared.png",
		"--files", "b/shared.png",
		"--as", "user",
	})
	if err == nil {
		t.Fatal("expected duplicate file name validation error")
	}
	if !strings.Contains(err.Error(), "duplicate file name") {
		t.Fatalf("err = %v, want duplicate file name", err)
	}
}
