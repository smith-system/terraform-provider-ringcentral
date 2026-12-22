package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

func init() {
	extraResources = append(extraResources, newSiteResource, newCallMonitoringGroupResource, newPagingGroupMembersResource,
		newEmergencyLocationResource, newCustomFieldResource, newMessageTemplateResource, newCallRecordingSettingsResource)
}

func structureUseState() []planmodifier.String {
	return []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
}

func structureRefID(ref *client.Ref) string {
	if ref == nil {
		return ""
	}
	return string(ref.ID)
}

// structurePick tracks an optional text only when it is configured, or always while importing.
func structurePick(api string, prior types.String, all bool) types.String {
	switch {
	case known(prior):
		return keepStr(api, prior)
	case all:
		return strOrNull(api)
	default:
		return types.StringNull()
	}
}

// structureFold is structurePick that also keeps the prior text when the API only changed its case or outer spaces.
func structureFold(api string, prior types.String, all bool) types.String {
	if known(prior) && strings.EqualFold(strings.TrimSpace(api), strings.TrimSpace(prior.ValueString())) {
		return prior
	}
	return structurePick(api, prior, all)
}

// structureConfigured returns the plan value only when the practitioner set the attribute in configuration.
func structureConfigured(plan, config types.String) types.String {
	if config.IsNull() {
		return types.StringNull()
	}
	return plan
}

// structureListIDs reads the ids of every record of a list endpoint.
func structureListIDs(ctx context.Context, c *client.Client, path, group string) ([]string, error) {
	records, err := client.List[client.Ref](ctx, c, path, group, 1000)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(records))
	for _, r := range records {
		ids = append(ids, string(r.ID))
	}
	return ids, nil
}
