// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package slides

import (
	"context"
	"fmt"

	"github.com/larksuite/cli/internal/output"
	"github.com/larksuite/cli/shortcuts/common"
)

// SlidesReplaceSlideXML rebuilds a slide in place by creating a replacement
// immediately before the old slide and then deleting the old slide.
var SlidesReplaceSlideXML = common.Shortcut{
	Service:     "slides",
	Command:     "+replace-slide-xml",
	Description: "Replace an existing slide by creating a new slide before it and deleting the old one",
	Risk:        "write",
	AuthTypes:   []string{"user", "bot"},
	Scopes:      []string{"slides:presentation:update", "slides:presentation:write_only", "docs:document.media:upload", "wiki:node:read"},
	Flags: []common.Flag{
		{Name: "presentation", Desc: "xml_presentation_id, slides URL, or wiki URL that resolves to slides", Required: true},
		{Name: "slide-id", Desc: "existing slide_id to replace", Required: true},
		{Name: "content", Desc: "replacement slide XML", Required: true, Input: []string{common.File, common.Stdin}},
		{Name: "asset-root", Desc: "optional base directory for @path image placeholders"},
	},
	Validate: func(ctx context.Context, runtime *common.RuntimeContext) error {
		if _, err := parsePresentationRef(runtime.Str("presentation")); err != nil {
			return err
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return err
		}
		_, _, err = collectSlidePlaceholderUploads(runtime, []string{runtime.Str("content")}, assetRoot)
		return err
	},
	DryRun: func(ctx context.Context, runtime *common.RuntimeContext) *common.DryRunAPI {
		ref, err := parsePresentationRef(runtime.Str("presentation"))
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}
		uploads, _, err := collectSlidePlaceholderUploads(runtime, []string{runtime.Str("content")}, assetRoot)
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}

		dry := common.NewDryRunAPI()
		parentNode := ref.Token
		step := 1
		if ref.Kind == "wiki" {
			parentNode = "<resolved_slides_token>"
			dry.Desc("Resolve wiki node, upload local assets, create replacement slide, then delete old slide").
				GET("/open-apis/wiki/v2/spaces/get_node").
				Desc("[1] Resolve wiki node to slides presentation").
				Params(map[string]any{"token": ref.Token})
			step = 2
		} else {
			dry.Desc("Upload local assets, create replacement slide, then delete old slide")
		}

		total := len(uploads) + step + 1
		for i, upload := range uploads {
			appendSlidesUploadDryRun(dry, upload.InputPath, parentNode, step+i)
		}
		createStep := step + len(uploads)
		deleteStep := createStep + 1
		dry.POST("/open-apis/slides_ai/v1/xml_presentations/<xml_presentation_id>/slide").
			Desc(fmt.Sprintf("[%d/%d] Create replacement slide before old slide", createStep, total)).
			Body(map[string]any{
				"slide":           map[string]any{"content": runtime.Str("content")},
				"before_slide_id": runtime.Str("slide-id"),
			})
		dry.DELETE("/open-apis/slides_ai/v1/xml_presentations/<xml_presentation_id>/slide").
			Desc(fmt.Sprintf("[%d/%d] Delete old slide", deleteStep, total)).
			Params(map[string]any{"slide_id": runtime.Str("slide-id"), "revision_id": -1})
		return dry.Set("presentation_id", ref.Token).Set("slide_id", runtime.Str("slide-id"))
	},
	Execute: func(ctx context.Context, runtime *common.RuntimeContext) error {
		ref, err := parsePresentationRef(runtime.Str("presentation"))
		if err != nil {
			return err
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return err
		}
		content := runtime.Str("content")
		uploads, placeholderToUpload, err := collectSlidePlaceholderUploads(runtime, []string{content}, assetRoot)
		if err != nil {
			return err
		}
		presentationID, err := resolvePresentationID(runtime, ref)
		if err != nil {
			return err
		}

		if len(uploads) > 0 {
			uploadTokens, uploaded, err := uploadLocalFiles(runtime, presentationID, uploads)
			if err != nil {
				return output.Errorf(output.ExitAPI, "api_error",
					"image upload failed before slide replacement: %v (presentation %s unchanged; %d image(s) uploaded before failure)",
					err, presentationID, uploaded)
			}
			content = replaceImagePlaceholders(content, mapPlaceholderTokens(placeholderToUpload, uploadTokens))
		}

		oldSlideID := runtime.Str("slide-id")
		newSlideID, createRevisionID, err := createSlide(runtime, presentationID, content, oldSlideID)
		if err != nil {
			return output.Errorf(output.ExitAPI, "api_error", "create replacement slide failed for %s: %v", oldSlideID, err)
		}

		deleteRevisionID, err := deleteSlide(runtime, presentationID, oldSlideID)
		if err != nil {
			return output.Errorf(output.ExitAPI, "api_error",
				"replacement slide %s was created before deleting old slide %s failed: %v",
				newSlideID, oldSlideID, err)
		}

		result := map[string]any{
			"presentation_id":      presentationID,
			"replaced_slide_id":    oldSlideID,
			"replacement_slide_id": newSlideID,
		}
		if createRevisionID > 0 {
			result["create_revision_id"] = createRevisionID
		}
		if deleteRevisionID > 0 {
			result["delete_revision_id"] = deleteRevisionID
		}
		result["images_uploaded"] = len(uploads)

		runtime.Out(result, nil)
		return nil
	},
}
