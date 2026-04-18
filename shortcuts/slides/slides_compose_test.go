// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package slides

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/larksuite/cli/internal/cmdutil"
	"github.com/larksuite/cli/internal/httpmock"
)

func TestSlidesComposeFromDirWithAssetRoot(t *testing.T) {
	dir := t.TempDir()
	withSlidesTestWorkingDir(t, dir)
	if err := os.Mkdir("slides", 0o755); err != nil {
		t.Fatalf("mkdir slides: %v", err)
	}
	if err := os.Mkdir("assets", 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile("assets/hero.png", []byte("hero"), 0o644); err != nil {
		t.Fatalf("write hero.png: %v", err)
	}
	if err := os.WriteFile("slides/01-cover.xml", []byte(`<slide xmlns="http://www.larkoffice.com/sml/2.0"><data><img src="@hero.png"/></data></slide>`), 0o644); err != nil {
		t.Fatalf("write slide 1: %v", err)
	}
	if err := os.WriteFile("slides/02-body.xml", []byte(`<slide xmlns="http://www.larkoffice.com/sml/2.0"><data><shape type="text" topLeftX="10" topLeftY="10" width="200" height="60"><content textType="title"><p>Body</p></content></shape></data></slide>`), 0o644); err != nil {
		t.Fatalf("write slide 2: %v", err)
	}

	f, stdout, _, reg := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations",
		Body: map[string]interface{}{
			"code": 0,
			"data": map[string]interface{}{
				"xml_presentation_id": "pres_compose",
				"revision_id":         1,
			},
		},
	})
	uploadStub := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/drive/v1/medias/upload_all",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"file_token": "tok_hero"}},
	}
	reg.Register(uploadStub)
	slideStub1 := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_compose/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"slide_id": "slide_1", "revision_id": 2}},
	}
	slideStub2 := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_compose/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"slide_id": "slide_2", "revision_id": 3}},
	}
	reg.Register(slideStub1)
	reg.Register(slideStub2)
	registerBatchQueryStub(reg, "pres_compose", "https://x.feishu.cn/slides/pres_compose")

	err := runSlidesShortcut(t, f, stdout, SlidesCompose, []string{
		"+compose",
		"--title", "Compose Demo",
		"--slides-dir", "slides",
		"--asset-root", "assets",
		"--as", "user",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data := decodeShortcutData(t, stdout)
	if data["xml_presentation_id"] != "pres_compose" {
		t.Fatalf("xml_presentation_id = %v, want pres_compose", data["xml_presentation_id"])
	}
	if data["images_uploaded"] != float64(1) {
		t.Fatalf("images_uploaded = %v, want 1", data["images_uploaded"])
	}
	if data["slides_added"] != float64(2) {
		t.Fatalf("slides_added = %v, want 2", data["slides_added"])
	}

	var body map[string]interface{}
	if err := json.Unmarshal(slideStub1.CapturedBody, &body); err != nil {
		t.Fatalf("decode slide body: %v", err)
	}
	slide, _ := body["slide"].(map[string]interface{})
	content, _ := slide["content"].(string)
	if !strings.Contains(content, "tok_hero") || strings.Contains(content, "@hero.png") {
		t.Fatalf("slide content = %q, want tokenized image", content)
	}
}

func TestSlidesComposeManifestTitleFallback(t *testing.T) {
	dir := t.TempDir()
	withSlidesTestWorkingDir(t, dir)
	manifest := `{"title":"Manifest Title","slides":[{"content":"<slide xmlns=\"http://www.larkoffice.com/sml/2.0\"><data></data></slide>"}]}`

	f, stdout, _, reg := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations",
		Body: map[string]interface{}{
			"code": 0,
			"data": map[string]interface{}{
				"xml_presentation_id": "pres_manifest",
				"revision_id":         1,
			},
		},
	})
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_manifest/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"slide_id": "slide_1", "revision_id": 2}},
	})
	registerBatchQueryStub(reg, "pres_manifest", "https://x.feishu.cn/slides/pres_manifest")

	err := runSlidesShortcut(t, f, stdout, SlidesCompose, []string{
		"+compose",
		"--manifest", manifest,
		"--as", "user",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data := decodeShortcutData(t, stdout)
	if data["title"] != "Manifest Title" {
		t.Fatalf("title = %v, want Manifest Title", data["title"])
	}
}

func TestSlidesComposeRejectsMissingSlideSources(t *testing.T) {
	t.Parallel()

	f, stdout, _, _ := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	err := runSlidesShortcut(t, f, stdout, SlidesCompose, []string{
		"+compose",
		"--title", "No Slides",
		"--as", "user",
	})
	if err == nil {
		t.Fatal("expected validation error when no slides provided")
	}
	if !strings.Contains(err.Error(), "--slides-dir") && !strings.Contains(err.Error(), "--manifest") {
		t.Fatalf("err = %v, want mention of slide source flags", err)
	}
}
