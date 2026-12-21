package provider

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
}

type sitesDataSource struct{ dataSourceBase }

func newSitesDataSource() datasource.DataSource { return &sitesDataSource{} }

type sitesModel struct {
	Sites []siteItem `tfsdk:"sites"`
}

type siteItem struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
	CallerIDName    types.String `tfsdk:"caller_id_name"`
	Code            types.String `tfsdk:"code"`
	City            types.String `tfsdk:"city"`
	State           types.String `tfsdk:"state"`
	Country         types.String `tfsdk:"country"`
	Timezone        types.String `tfsdk:"timezone"`
}

func (d *sitesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sites"
}

func (d *sitesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the sites of a multi-site account. The main site has the id `main-site`.",
		Attributes: map[string]schema.Attribute{
			"sites": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The sites of the account.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               computedString("Internal identifier of the site."),
						"name":             computedString("Site name."),
						"extension_number": computedString("Extension number of the site."),
						"caller_id_name":   computedString("Caller ID name of the site."),
						"code":             computedString("Site code."),
						"city":             computedString("City of the business address."),
						"state":            computedString("State of the business address."),
						"country":          computedString("Country of the business address."),
						"timezone":         computedString("Name of the site timezone."),
					},
				},
			},
		},
	}
}

func (d *sitesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	sites, err := client.List[client.Site](ctx, d.client, client.Account+"/sites", client.GroupLight, 0)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral sites", err, access{"ReadAccounts", "ReadExtensions"})
		return
	}
	m := sitesModel{Sites: make([]siteItem, 0, len(sites))}
	for _, s := range sites {
		item := siteItem{
			ID:              idOrNull(s.ID),
			Name:            strOrNull(s.Name),
			ExtensionNumber: strOrNull(s.ExtensionNumber),
			CallerIDName:    strOrNull(s.CallerIDName),
			Code:            strOrNull(s.Code),
			City:            types.StringNull(),
			State:           types.StringNull(),
			Country:         types.StringNull(),
			Timezone:        types.StringNull(),
		}
		if a := s.BusinessAddress; a != nil {
			item.City, item.State, item.Country = strOrNull(a.City), strOrNull(a.State), strOrNull(a.Country)
		}
		if rs := s.RegionalSettings; rs != nil && rs.Timezone != nil {
			item.Timezone = strOrNull(rs.Timezone.Name)
		}
		m.Sites = append(m.Sites, item)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type callQueuesDataSource struct{ dataSourceBase }

func newCallQueuesDataSource() datasource.DataSource { return &callQueuesDataSource{} }

type callQueuesModel struct {
	CallQueues []callQueueItem `tfsdk:"call_queues"`
}

type callQueueItem struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
	Status          types.String `tfsdk:"status"`
}

func (d *callQueuesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_call_queues"
}

func (d *callQueuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the call queues of the account.",
		Attributes: map[string]schema.Attribute{
			"call_queues": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The call queues of the account.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               computedString("Internal identifier of the call queue."),
						"name":             computedString("Queue name."),
						"extension_number": computedString("Extension number of the queue."),
						"status":           computedString("Queue status, when the API reports it."),
					},
				},
			},
		},
	}
}

func (d *callQueuesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	queues, err := client.List[client.CallQueue](ctx, d.client, client.Account+"/call-queues", client.GroupMedium, 1000)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral call queues", err, access{"ReadAccounts", "ReadExtensions"})
		return
	}
	m := callQueuesModel{CallQueues: make([]callQueueItem, 0, len(queues))}
	for _, q := range queues {
		m.CallQueues = append(m.CallQueues, callQueueItem{
			ID:              idOrNull(q.ID),
			Name:            strOrNull(q.Name),
			ExtensionNumber: strOrNull(q.ExtensionNumber),
			Status:          strOrNull(q.Status),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type ivrMenusDataSource struct{ dataSourceBase }

func newIVRMenusDataSource() datasource.DataSource { return &ivrMenusDataSource{} }

type ivrMenusModel struct {
	IVRMenus []ivrMenuItem `tfsdk:"ivr_menus"`
}

type ivrMenuItem struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
}

func (d *ivrMenusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ivr_menus"
}

func (d *ivrMenusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the IVR menus of the account.",
		Attributes: map[string]schema.Attribute{
			"ivr_menus": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The IVR menus of the account.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               computedString("Internal identifier of the IVR menu."),
						"name":             computedString("Menu name."),
						"extension_number": computedString("Extension number of the menu."),
					},
				},
			},
		},
	}
}

func (d *ivrMenusDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	menus, err := client.List[client.IVRMenu](ctx, d.client, client.Account+"/ivr-menus", client.GroupMedium, 0)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral IVR menus", err, access{"ReadAccounts", "AutoReceptionist"})
		return
	}
	m := ivrMenusModel{IVRMenus: make([]ivrMenuItem, 0, len(menus))}
	for _, menu := range menus {
		m.IVRMenus = append(m.IVRMenus, ivrMenuItem{
			ID:              idOrNull(menu.ID),
			Name:            strOrNull(menu.Name),
			ExtensionNumber: strOrNull(menu.ExtensionNumber),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type userRolesDataSource struct{ dataSourceBase }

func newUserRolesDataSource() datasource.DataSource { return &userRolesDataSource{} }

type userRolesModel struct {
	CustomOnly types.Bool     `tfsdk:"custom_only"`
	Roles      []userRoleItem `tfsdk:"roles"`
}

type userRoleItem struct {
	ID             types.String `tfsdk:"id"`
	DisplayName    types.String `tfsdk:"display_name"`
	Description    types.String `tfsdk:"description"`
	Custom         types.Bool   `tfsdk:"custom"`
	Scope          types.String `tfsdk:"scope"`
	SiteCompatible types.Bool   `tfsdk:"site_compatible"`
}

func (d *userRolesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_roles"
}

func (d *userRolesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the user roles of the account, both standard and custom.",
		Attributes: map[string]schema.Attribute{
			"custom_only": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Set to `true` to return only custom roles, or to `false` to return only standard roles.",
			},
			"roles": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The matching roles.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              computedString("Internal identifier of the role."),
						"display_name":    computedString("Name of the role as shown in the admin portal."),
						"description":     computedString("Role description."),
						"custom":          schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the role is a custom role."},
						"scope":           computedString("Range of objects the role applies to."),
						"site_compatible": schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the role can be limited to sites."},
					},
				},
			},
		},
	}
}

func (d *userRolesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m userRolesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	query := url.Values{}
	if known(m.CustomOnly) {
		query.Set("custom", m.CustomOnly.String())
	}
	roles, err := client.List[client.UserRole](ctx, d.client, client.WithQuery(client.Account+"/user-role", query), client.GroupMedium, 1000)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list RingCentral user roles", err, access{"ReadAccounts", "ReadUserRoles"})
		return
	}
	m.Roles = make([]userRoleItem, 0, len(roles))
	for _, r := range roles {
		m.Roles = append(m.Roles, userRoleItem{
			ID:             idOrNull(r.ID),
			DisplayName:    strOrNull(r.DisplayName),
			Description:    strOrNull(r.Description),
			Custom:         boolOrNull(r.Custom),
			Scope:          strOrNull(r.Scope),
			SiteCompatible: boolOrNull(r.SiteCompatible),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
