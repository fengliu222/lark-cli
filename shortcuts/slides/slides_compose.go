// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package slides

import (
	"context"
	"fmt"

	"github.com/larksuite/cli/internal/output"
	"github.com/larksuite/cli/shortcuts/common"
)

// SlidesCompose creates a new presentation from a directory or manifest of
// slide XML files and auto-uploads local @path image placeholders.
var SlidesCompose = common.Shortcut{
	Service:     "slides",
	Command:     "+compose",
	Description: "Create a slides presentation from slide XML files with automatic local image upload",
	Risk:        "write",
	AuthTypes:   []string{"user", "bot"},
	Scopes:      []string{"slides:presentation:create", "slides:presentation:write_only", "docs:document.media:upload"},
	Flags: []common.Flag{
		{Name: "title", Desc: "presentation title (defaults to manifest title or Untitled)"},
		{Name: "slides-dir", Desc: "directory containing .xml slide files, applied in lexical order"},
		{Name: "manifest", Desc: "compose manifest JSON", Input: []string{common.File, common.Stdin}},
		{Name: "asset-root", Desc: "optional base directory for @path image placeholders"},
	},
	Validate: func(ctx context.Context, runtime *common.RuntimeContext) error {
		manifest, err := parseComposeManifest(runtime.Str("manifest"))
		if err != nil {
			return err
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return err
		}
		slides, err := resolveComposeSlides(runtime, runtime.Str("slides-dir"), manifest)
		if err != nil {
			return err
		}
		_, _, err = collectSlidePlaceholderUploads(runtime, slideContents(slides), assetRoot)
		return err
	},
	DryRun: func(ctx context.Context, runtime *common.RuntimeContext) *common.DryRunAPI {
		manifest, err := parseComposeManifest(runtime.Str("manifest"))
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		slides, err := resolveComposeSlides(runtime, runtime.Str("slides-dir"), manifest)
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		uploads, _, err := collectSlidePlaceholderUploads(runtime, slideContents(slides), assetRoot)
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}

		title := effectiveTitle(runtime.Str("title"))
		if title == "Untitled" && manifest.Title != "" {
			title = effectiveTitle(manifest.Title)
		}

		total := 1 + len(uploads) + len(slides)
		dry := common.NewDryRunAPI().
			Desc(fmt.Sprintf("Create presentation from %d slide(s)", len(slides))).
			POST("/open-apis/slides_ai/v1/xml_presentations").
			Desc(fmt.Sprintf("[1/%d] Create presentation", total)).
			Body(map[string]any{
				"xml_presentation": map[string]any{"content": buildPresentationXML(title)},
			})

		for i, upload := range uploads {
			appendSlidesUploadDryRun(dry, upload.InputPath, "<xml_presentation_id>", i+2)
		}

		stepStart := 2 + len(uploads)
		for i, slide := range slides {
			dry.POST("/open-apis/slides_ai/v1/xml_presentations/<xml_presentation_id>/slide").
				Desc(fmt.Sprintf("[%d/%d] Add slide %d from %s", stepStart+i, total, i+1, slide.Name)).
				Body(map[string]any{
					"slide": map[string]any{"content": slide.Content},
				})
		}

		if runtime.IsBot() {
			dry.Desc("After creation succeeds in bot mode, the CLI will also try to grant the current CLI user full_access (可管理权限) on the new presentation.")
		}
		return dry.Set("title", title).Set("slide_count", len(slides))
	},
	Execute: func(ctx context.Context, runtime *common.RuntimeContext) error {
		manifest, err := parseComposeManifest(runtime.Str("manifest"))
		if err != nil {
			return err
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return err
		}
		slides, err := resolveComposeSlides(runtime, runtime.Str("slides-dir"), manifest)
		if err != nil {
			return err
		}
		uploads, placeholderToUpload, err := collectSlidePlaceholderUploads(runtime, slideContents(slides), assetRoot)
		if err != nil {
			return err
		}

		title := effectiveTitle(runtime.Str("title"))
		if title == "Untitled" && manifest.Title != "" {
			title = effectiveTitle(manifest.Title)
		}
		presentationID, revisionID, err := createPresentation(runtime, title)
		if err != nil {
			return err
		}

		result := map[string]any{
			"xml_presentation_id": presentationID,
			"title":               title,
		}
		if revisionID > 0 {
			result["revision_id"] = revisionID
		}

		if len(uploads) > 0 {
			uploadTokens, uploaded, err := uploadLocalFiles(runtime, presentationID, uploads)
			if err != nil {
				return output.Errorf(output.ExitAPI, "api_error",
					"image upload failed: %v (presentation %s was created; %d image(s) uploaded before failure)",
					err, presentationID, uploaded)
			}
			placeholderTokens := mapPlaceholderTokens(placeholderToUpload, uploadTokens)
			for i := range slides {
				slides[i].Content = replaceImagePlaceholders(slides[i].Content, placeholderTokens)
			}
			result["images_uploaded"] = uploaded
		}

		slideIDs := make([]string, 0, len(slides))
		for i, slide := range slides {
			slideID, _, err := createSlide(runtime, presentationID, slide.Content, "")
			if err != nil {
				return output.Errorf(output.ExitAPI, "api_error",
					"slide %d/%d (%s) failed: %v (presentation %s was created; %d slide(s) added before failure)",
					i+1, len(slides), slide.Name, err, presentationID, i)
			}
			if slideID != "" {
				slideIDs = append(slideIDs, slideID)
			}
		}
		result["slide_ids"] = slideIDs
		result["slides_added"] = len(slideIDs)

		if url := fetchPresentationURL(runtime, presentationID); url != "" {
			result["url"] = url
		}
		if grant := common.AutoGrantCurrentUserDrivePermission(runtime, presentationID, "slides"); grant != nil {
			result["permission_grant"] = grant
		}

		runtime.Out(result, nil)
		return nil
	},
}

func slideContents(slides []slideSource) []string {
	out := make([]string, 0, len(slides))
	for _, slide := range slides {
		out = append(out, slide.Content)
	}
	return out
}
