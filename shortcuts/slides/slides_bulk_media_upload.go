// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package slides

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/larksuite/cli/internal/output"
	"github.com/larksuite/cli/internal/vfs"
	"github.com/larksuite/cli/shortcuts/common"
)

var supportedBulkUploadExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".gif":  true,
	".bmp":  true,
	".svg":  true,
}

// SlidesBulkMediaUpload uploads multiple local images to a slides
// presentation and returns a stable filename -> file_token map.
var SlidesBulkMediaUpload = common.Shortcut{
	Service:     "slides",
	Command:     "+bulk-media-upload",
	Description: "Upload multiple local images to a slides presentation and return a filename->file_token map",
	Risk:        "write",
	Scopes:      []string{"docs:document.media:upload", "wiki:node:read"},
	AuthTypes:   []string{"user", "bot"},
	Flags: []common.Flag{
		{Name: "presentation", Desc: "xml_presentation_id, slides URL, or wiki URL that resolves to slides", Required: true},
		{Name: "files", Type: "string_array", Desc: "local image path; repeatable"},
		{Name: "dir", Desc: "local directory to scan for image files (non-recursive)"},
		{Name: "asset-root", Desc: "optional base directory for --files; paths are resolved relative to this directory"},
	},
	Validate: func(ctx context.Context, runtime *common.RuntimeContext) error {
		if _, err := parsePresentationRef(runtime.Str("presentation")); err != nil {
			return err
		}
		if len(runtime.StrArray("files")) == 0 && runtime.Str("dir") == "" {
			return common.FlagErrorf("specify --files or --dir")
		}
		assetRoot, err := validateAssetRoot(runtime, runtime.Str("asset-root"))
		if err != nil {
			return err
		}
		_, _, err = resolveBulkUploadSpecs(runtime, runtime.StrArray("files"), runtime.Str("dir"), assetRoot)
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
		uploads, filenames, err := resolveBulkUploadSpecs(runtime, runtime.StrArray("files"), runtime.Str("dir"), assetRoot)
		if err != nil {
			return common.NewDryRunAPI().Set("error", err.Error())
		}

		dry := common.NewDryRunAPI()
		parentNode := ref.Token
		step := 1
		if ref.Kind == "wiki" {
			parentNode = "<resolved_slides_token>"
			dry.Desc("2-step orchestration: resolve wiki → upload media").
				GET("/open-apis/wiki/v2/spaces/get_node").
				Desc("[1] Resolve wiki node to slides presentation").
				Params(map[string]any{"token": ref.Token})
			step = 2
		} else {
			dry.Desc(fmt.Sprintf("Upload %d local file(s) to slides presentation", len(uploads)))
		}

		total := len(uploads) + step - 1
		for i, upload := range uploads {
			appendSlidesUploadDryRun(dry, upload.InputPath, parentNode, step+i)
			dry.Desc(fmt.Sprintf("[%d/%d] Upload %s", step+i, total, upload.FileName))
		}
		return dry.Set("presentation_id", ref.Token).Set("file_names", filenames)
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
		uploads, filenames, err := resolveBulkUploadSpecs(runtime, runtime.StrArray("files"), runtime.Str("dir"), assetRoot)
		if err != nil {
			return err
		}
		presentationID, err := resolvePresentationID(runtime, ref)
		if err != nil {
			return err
		}

		fileTokens := make(map[string]string, len(uploads))
		uploaded := make([]map[string]any, 0, len(uploads))
		for i, upload := range uploads {
			fmt.Fprintf(runtime.IO().ErrOut, "Uploading %d/%d: %s (%s)\n",
				i+1, len(uploads), upload.FileName, common.FormatSize(upload.Size))
			token, err := uploadSlidesMedia(runtime, upload.InputPath, upload.FileName, upload.Size, presentationID)
			if err != nil {
				return output.Errorf(output.ExitAPI, "api_error",
					"bulk media upload failed on %s after %d/%d file(s): %v",
					upload.FileName, i, len(uploads), err)
			}
			fileTokens[upload.FileName] = token
			uploaded = append(uploaded, map[string]any{
				"file_name":  upload.FileName,
				"file_path":  upload.InputPath,
				"file_token": token,
				"size":       upload.Size,
			})
		}

		runtime.Out(map[string]any{
			"presentation_id": presentationID,
			"uploaded_count":  len(uploaded),
			"file_names":      filenames,
			"file_tokens":     fileTokens,
			"files":           uploaded,
		}, nil)
		return nil
	},
}

func resolveBulkUploadSpecs(runtime *common.RuntimeContext, rawFiles []string, dir string, assetRoot string) ([]localUploadSpec, []string, error) {
	var uploads []localUploadSpec
	seenPaths := map[string]bool{}

	addUpload := func(path string) error {
		spec, err := validateLocalUpload(runtime, path, "file not found")
		if err != nil {
			return err
		}
		if seenPaths[spec.InputPath] {
			return nil
		}
		seenPaths[spec.InputPath] = true
		uploads = append(uploads, spec)
		return nil
	}

	for _, rawFile := range rawFiles {
		path := maybeResolveAgainstRoot(assetRoot, rawFile)
		if err := addUpload(path); err != nil {
			return nil, nil, err
		}
	}

	if strings.TrimSpace(dir) != "" {
		dirUploads, err := collectUploadsFromDir(runtime, dir)
		if err != nil {
			return nil, nil, err
		}
		for _, upload := range dirUploads {
			if err := addUpload(upload.InputPath); err != nil {
				return nil, nil, err
			}
		}
	}

	if len(uploads) == 0 {
		return nil, nil, output.ErrValidation("no uploadable files found")
	}

	byName := make(map[string]string, len(uploads))
	fileNames := make([]string, 0, len(uploads))
	for _, upload := range uploads {
		if prev, exists := byName[upload.FileName]; exists && prev != upload.InputPath {
			return nil, nil, output.ErrValidation("duplicate file name %q from %s and %s; rename one file before bulk upload",
				upload.FileName, prev, upload.InputPath)
		}
		byName[upload.FileName] = upload.InputPath
		fileNames = append(fileNames, upload.FileName)
	}
	return uploads, fileNames, nil
}

func collectUploadsFromDir(runtime *common.RuntimeContext, dir string) ([]localUploadSpec, error) {
	resolvedDir, err := validateSlidesDir(runtime, dir)
	if err != nil {
		return nil, err
	}
	entries, err := vfs.ReadDir(resolvedDir)
	if err != nil {
		return nil, output.Errorf(output.ExitInternal, "io", "cannot read upload directory %s: %v", dir, err)
	}

	var uploads []localUploadSpec
	for _, entry := range entries {
		if entry.IsDir() || !supportedBulkUploadExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			continue
		}
		spec, err := validateLocalUpload(runtime, filepath.Join(dir, entry.Name()), "file not found")
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, spec)
	}
	if len(uploads) == 0 {
		return nil, output.ErrValidation("--dir %s contains no supported image files", dir)
	}
	return uploads, nil
}
