package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

// extraResources and extraDataSources are filled from init by the feature files of later releases.
var (
	extraResources   []func() resource.Resource
	extraDataSources []func() datasource.DataSource
)

// access names the app scope and user permission an API call needs, for error messages.
type access struct {
	scope      string
	permission string
}

func clientFromData(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. This is a bug in the provider.", data))
		return nil
	}
	return c
}

type resourceBase struct {
	client *client.Client
}

func (r *resourceBase) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromData(req.ProviderData, &resp.Diagnostics)
}

type dataSourceBase struct {
	client *client.Client
}

func (d *dataSourceBase) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromData(req.ProviderData, &resp.Diagnostics)
}

func addAPIError(diags *diag.Diagnostics, action string, err error, need access) {
	var apiErr *client.APIError
	detail := err.Error()
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case 403:
			detail += fmt.Sprintf("\n\nRingCentral refused the request. The app needs the %q scope and the user the JWT "+
				"belongs to needs the %q permission for this object. A role that is limited to some sites or to the "+
				"user's own extension is refused for objects outside that range.", need.scope, need.permission)
		case 401:
			detail += "\n\nRingCentral rejected the credentials. Check client_id, client_secret, jwt and server_url, " +
				"and that the JWT was issued for this app."
		case 429:
			detail += "\n\nThe rate limit was still exceeded after several retries. Lower the parallelism and try again."
		}
	}
	diags.AddError("Unable to "+action, detail)
}

func strOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func idOrNull(id client.ID) types.String {
	return strOrNull(string(id))
}

func boolOrNull(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

func intOrNull(n int64) types.Int64 {
	if n == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(n)
}

// keepStr prefers the API value and falls back to the prior value when the API omits the field.
func keepStr(api string, prior types.String) types.String {
	if api != "" {
		return types.StringValue(api)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

func keepBool(api *bool, prior types.Bool) types.Bool {
	if api != nil {
		return types.BoolValue(*api)
	}
	if prior.IsUnknown() {
		return types.BoolNull()
	}
	return prior
}

func keepInt(api *int64, prior types.Int64) types.Int64 {
	if api != nil {
		return types.Int64Value(*api)
	}
	if prior.IsUnknown() {
		return types.Int64Null()
	}
	return prior
}

func known(v attr.Value) bool {
	return !v.IsNull() && !v.IsUnknown()
}

func boolPtr(v types.Bool) *bool {
	if !known(v) {
		return nil
	}
	b := v.ValueBool()
	return &b
}

func intPtr(v types.Int64) *int64 {
	if !known(v) {
		return nil
	}
	n := v.ValueInt64()
	return &n
}

func refOrNil(v types.String) *client.Ref {
	if !known(v) || v.ValueString() == "" {
		return nil
	}
	return &client.Ref{ID: client.ID(v.ValueString())}
}

func stringSet(values []string) types.Set {
	sort.Strings(values)
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func setStrings(ctx context.Context, set types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if !known(set) {
		return out
	}
	diags.Append(set.ElementsAs(ctx, &out, false)...)
	return out
}

// difference returns the members of a that are not in b.
func difference(a, b []string) []string {
	seen := make(map[string]bool, len(b))
	for _, v := range b {
		seen[v] = true
	}
	out := []string{}
	for _, v := range a {
		if !seen[v] {
			out = append(out, v)
		}
	}
	return out
}
