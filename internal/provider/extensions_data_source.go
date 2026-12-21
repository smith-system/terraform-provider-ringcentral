package provider

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

type extensionsDataSource struct{ dataSourceBase }

func newExtensionsDataSource() datasource.DataSource { return &extensionsDataSource{} }

type extensionsModel struct {
	Types      types.Set           `tfsdk:"types"`
	Statuses   types.Set           `tfsdk:"statuses"`
	Extensions []extensionListItem `tfsdk:"extensions"`
}

type extensionListItem struct {
	ID              types.String `tfsdk:"id"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
	Status          types.String `tfsdk:"status"`
	FirstName       types.String `tfsdk:"first_name"`
	LastName        types.String `tfsdk:"last_name"`
	Email           types.String `tfsdk:"email"`
	Department      types.String `tfsdk:"department"`
	JobTitle        types.String `tfsdk:"job_title"`
	SiteID          types.String `tfsdk:"site_id"`
	Hidden          types.Bool   `tfsdk:"hidden"`
}

func (d *extensionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extensions"
}

func (d *extensionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the extensions of the account, optionally filtered by type and status.",
		Attributes: map[string]schema.Attribute{
			"types": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Only return extensions of these types, for example `User`, `Department` (call queue), " +
					"`IvrMenu`, `Announcement`, `Voicemail`, `SharedLinesGroup`, `PagingOnly`, `ParkLocation`, `Limited` or `Site`.",
			},
			"statuses": schema.SetAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Only return extensions in these states: `Enabled`, `Disabled`, `NotActivated` or `Unassigned`.",
			},
			"extensions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The matching extensions.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               str("Internal identifier of the extension."),
						"extension_number": str("Short extension number."),
						"name":             str("Display name."),
						"type":             str("Extension type."),
						"status":           str("Extension status."),
						"first_name":       str("Contact first name."),
						"last_name":        str("Contact last name."),
						"email":            str("Contact email."),
						"department":       str("Contact department."),
						"job_title":        str("Contact job title."),
						"site_id":          str("Identifier of the site the extension belongs to."),
						"hidden":           schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the extension is hidden from the company directory."},
					},
				},
			},
		},
	}
}

func (d *extensionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m extensionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	query := url.Values{}
	for _, t := range setStrings(ctx, m.Types, &resp.Diagnostics) {
		query.Add("type", t)
	}
	for _, s := range setStrings(ctx, m.Statuses, &resp.Diagnostics) {
		query.Add("status", s)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	exts, err := client.List[client.Extension](ctx, d.client, client.WithQuery(client.Account+"/extension", query), client.GroupMedium, 1000)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral extensions", err, access{"ReadAccounts", "ReadExtensions"})
		return
	}
	m.Extensions = make([]extensionListItem, 0, len(exts))
	for _, e := range exts {
		item := extensionListItem{
			ID:              idOrNull(e.ID),
			ExtensionNumber: strOrNull(e.ExtensionNumber),
			Name:            strOrNull(e.Name),
			Type:            strOrNull(e.Type),
			Status:          strOrNull(e.Status),
			FirstName:       types.StringNull(),
			LastName:        types.StringNull(),
			Email:           types.StringNull(),
			Department:      types.StringNull(),
			JobTitle:        types.StringNull(),
			SiteID:          types.StringNull(),
			Hidden:          boolOrNull(e.Hidden),
		}
		if c := e.Contact; c != nil {
			item.FirstName = strOrNull(c.FirstName)
			item.LastName = strOrNull(c.LastName)
			item.Email = strOrNull(c.Email)
			item.Department = strOrNull(c.Department)
			item.JobTitle = strOrNull(c.JobTitle)
		}
		if e.Site != nil {
			item.SiteID = idOrNull(e.Site.ID)
		}
		m.Extensions = append(m.Extensions, item)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
