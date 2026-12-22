package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	audioSourceDescription = "Path to the audio file on the machine that runs the plan, as an `.mp3` or `.wav` file. " +
		"Use `path.module` to keep it relative to the configuration. The path itself is not sent to RingCentral, so " +
		"moving the file without changing its content does not upload it again."
	audioHashDescription = "SHA-256 hash of the content of `source`, in hex. It is computed from the file during " +
		"plan, and a change replaces the resource, because RingCentral has no call that replaces uploaded audio."
)

// audioFile is a local audio file that was read for upload.
type audioFile struct {
	name        string
	contentType string
	content     []byte
	hash        string
}

func audioContentType(source string) (string, error) {
	switch strings.ToLower(filepath.Ext(source)) {
	case ".mp3":
		return "audio/mpeg", nil
	case ".wav":
		return "audio/wav", nil
	}
	return "", fmt.Errorf("%q is not an .mp3 or .wav file. RingCentral accepts audio as MP3 or WAV only", source)
}

func loadAudio(source string) (*audioFile, error) {
	contentType, err := audioContentType(source)
	if err != nil {
		return nil, err
	}
	content, err := os.ReadFile(source)
	if err != nil {
		return nil, fmt.Errorf("the audio file %q cannot be read: %w. A relative path is resolved from the directory "+
			"the plan runs in; use path.module to point at a file next to the configuration", source, err)
	}
	if len(content) == 0 {
		return nil, fmt.Errorf("the audio file %q is empty", source)
	}
	sum := sha256.Sum256(content)
	return &audioFile{name: filepath.Base(source), contentType: contentType, content: content, hash: hex.EncodeToString(sum[:])}, nil
}

// loadPlannedAudio reads the file for an upload and refuses content that differs from the planned hash.
func loadPlannedAudio(source, plannedHash types.String, diags *diag.Diagnostics) *audioFile {
	file, err := loadAudio(source.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("source"), "Unable to read the audio file", err.Error())
		return nil
	}
	if known(plannedHash) && plannedHash.ValueString() != file.hash {
		diags.AddAttributeError(path.Root("source"), "The audio file changed after the plan was made",
			fmt.Sprintf("The content of %q no longer matches the hash in the plan. Nothing was uploaded. Run the plan again.", source.ValueString()))
		return nil
	}
	return file
}

// settleAudioHash returns the hash to store after an in-place update, which never uploads.
func settleAudioHash(source, plannedHash, stateHash types.String, diags *diag.Diagnostics) types.String {
	if known(plannedHash) {
		return plannedHash
	}
	file, err := loadAudio(source.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("source"), "Unable to read the audio file", err.Error())
		return stateHash
	}
	if known(stateHash) && stateHash.ValueString() != file.hash {
		diags.AddAttributeError(path.Root("source"), "The audio content changed, but the path was not known during plan",
			"New audio needs a replacement, which has to be planned. Nothing was uploaded. Run the plan again now that the path is known.")
		return stateHash
	}
	return types.StringValue(file.hash)
}

type audioSourceValidator struct{}

func (audioSourceValidator) Description(context.Context) string {
	return "must be the path of an .mp3 or .wav file"
}

func (v audioSourceValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (audioSourceValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !known(req.ConfigValue) {
		return
	}
	if _, err := audioContentType(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported audio file type", err.Error())
	}
}

// audioHashModifier plans the hash of the file named by source and asks for a replacement when it differs from state.
type audioHashModifier struct{}

func (audioHashModifier) Description(context.Context) string {
	return "Reads the audio file during plan and replaces the resource when its content changed."
}

func (m audioHashModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (audioHashModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var source types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source"), &source)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !known(source) {
		resp.PlanValue = types.StringUnknown()
		return
	}
	file, err := loadAudio(source.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("source"), "Unable to read the audio file", err.Error())
		return
	}
	resp.PlanValue = types.StringValue(file.hash)
	if known(req.StateValue) && req.StateValue.ValueString() != file.hash {
		resp.RequiresReplace = true
	}
}

// audioFilenameModifier defaults the display name to the base name of source.
type audioFilenameModifier struct{}

func (audioFilenameModifier) Description(context.Context) string {
	return "Defaults to the base name of source."
}

func (m audioFilenameModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (audioFilenameModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() || !req.ConfigValue.IsNull() {
		return
	}
	var source types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source"), &source)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !known(source) {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = types.StringValue(filepath.Base(source.ValueString()))
}
