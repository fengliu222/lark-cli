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

func TestSlidesReplaceSlideXMLWithAssetRoot(t *testing.T) {
	dir := t.TempDir()
	withSlidesTestWorkingDir(t, dir)
	if err := os.Mkdir("assets", 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile("assets/replacement.png", []byte("img"), 0o644); err != nil {
		t.Fatalf("write replacement.png: %v", err)
	}

	f, stdout, _, reg := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	uploadStub := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/drive/v1/medias/upload_all",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"file_token": "tok_img"}},
	}
	reg.Register(uploadStub)
	createStub := &httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_replace/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"slide_id": "slide_new", "revision_id": 10}},
	}
	deleteStub := &httpmock.Stub{
		Method: "DELETE",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_replace/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"revision_id": 11}},
	}
	reg.Register(createStub)
	reg.Register(deleteStub)

	err := runSlidesShortcut(t, f, stdout, SlidesReplaceSlideXML, []string{
		"+replace-slide-xml",
		"--presentation", "pres_replace",
		"--slide-id", "slide_old",
		"--content", `<slide xmlns="http://www.larkoffice.com/sml/2.0"><data><img src="@replacement.png"/></data></slide>`,
		"--asset-root", "assets",
		"--as", "user",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data := decodeShortcutData(t, stdout)
	if data["replaced_slide_id"] != "slide_old" {
		t.Fatalf("replaced_slide_id = %v, want slide_old", data["replaced_slide_id"])
	}
	if data["replacement_slide_id"] != "slide_new" {
		t.Fatalf("replacement_slide_id = %v, want slide_new", data["replacement_slide_id"])
	}

	var createBody map[string]interface{}
	if err := json.Unmarshal(createStub.CapturedBody, &createBody); err != nil {
		t.Fatalf("decode create body: %v", err)
	}
	if createBody["before_slide_id"] != "slide_old" {
		t.Fatalf("before_slide_id = %v, want slide_old", createBody["before_slide_id"])
	}
	slide, _ := createBody["slide"].(map[string]interface{})
	content, _ := slide["content"].(string)
	if !strings.Contains(content, "tok_img") || strings.Contains(content, "@replacement.png") {
		t.Fatalf("replacement content = %q, want tokenized image", content)
	}
}

func TestSlidesReplaceSlideXMLDeleteFailureIncludesNewSlideID(t *testing.T) {
	t.Parallel()

	f, stdout, _, reg := cmdutil.TestFactory(t, slidesTestConfig(t, ""))
	reg.Register(&httpmock.Stub{
		Method: "POST",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_replace/slide",
		Body:   map[string]interface{}{"code": 0, "data": map[string]interface{}{"slide_id": "slide_new", "revision_id": 10}},
	})
	reg.Register(&httpmock.Stub{
		Method: "DELETE",
		URL:    "/open-apis/slides_ai/v1/xml_presentations/pres_replace/slide",
		Body:   map[string]interface{}{"code": 400, "msg": "cannot delete"},
	})

	err := runSlidesShortcut(t, f, stdout, SlidesReplaceSlideXML, []string{
		"+replace-slide-xml",
		"--presentation", "pres_replace",
		"--slide-id", "slide_old",
		"--content", `<slide xmlns="http://www.larkoffice.com/sml/2.0"><data></data></slide>`,
		"--as", "user",
	})
	if err == nil {
		t.Fatal("expected delete failure")
	}
	if !strings.Contains(err.Error(), "slide_new") {
		t.Fatalf("err = %v, want new slide id for recovery", err)
	}
}
