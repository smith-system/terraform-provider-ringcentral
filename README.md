# Terraform and OpenTofu provider for RingCentral

Manage a RingCentral RingEX phone system as code: call queues, IVR menus, business hours, answering rules,
custom user roles and extension settings.

This is a community provider. It is not made or supported by RingCentral.

```terraform
terraform {
  required_providers {
    ringcentral = {
      source  = "smith-system/ringcentral"
      version = "~> 0.2"
    }
  }
}

provider "ringcentral" {}

data "ringcentral_extensions" "agents" {
  types    = ["User"]
  statuses = ["Enabled"]
}

resource "ringcentral_call_queue" "support" {
  name                 = "Support"
  extension_number     = "200"
  email                = "support@example.com"
  member_extension_ids = data.ringcentral_extensions.agents.extensions[*].id
}
```

Full documentation is in [docs/](docs/index.md) and on the registry page of the provider.

## Status

The read paths of the first release have been run against a real RingEX account. The write paths (create,
update, delete), and everything added in 0.2.0, are built from the RingCentral API reference and tested against
a mock of the API. They have not yet been run against a real account. Try a change on something unimportant
first, and read the plan.

## Signing in

The provider uses the JWT auth flow.

1. In the RingCentral Developer Console, create a REST API app with the auth flow "JWT auth flow" and mark it
   private to your account.
2. Give the app the scopes for what you want to manage (see the table below). `ReadAccounts` is enough for the
   data sources.
3. Signed in as the user the provider should act as, create a JWT credential for that app.
4. Pass the three values to the provider, preferably through the environment:

| Provider argument | Environment variable    |
|-------------------|-------------------------|
| `client_id`       | `RC_APP_CLIENT_ID`      |
| `client_secret`   | `RC_APP_CLIENT_SECRET`  |
| `jwt`             | `RC_USER_JWT`           |
| `server_url`      | `RC_SERVER_URL`         |

`server_url` is optional and defaults to `https://platform.ringcentral.com`.

What the provider may read and change is decided twice: by the scopes of the app, and by the role of the user the
JWT belongs to. A Super Admin can do everything below. A role that is limited to some sites or to the user's own
extension gets `HTTP 403` for objects outside that range, and the provider reports which scope and permission the
call needs.

## What is covered

### Data sources

| Data source                  | Reads                                                        |
|------------------------------|--------------------------------------------------------------|
| `ringcentral_account`        | Account id, main number, status, operator, plan, regional settings |
| `ringcentral_service_info`   | Service plan, billing plan, limits, feature flags            |
| `ringcentral_extensions`     | Extensions, filtered by type and status                      |
| `ringcentral_phone_numbers`  | Company and extension phone numbers                          |
| `ringcentral_sites`          | Sites of a multi-site account                                |
| `ringcentral_call_queues`    | Call queues                                                  |
| `ringcentral_ivr_menus`      | IVR menus                                                    |
| `ringcentral_user_roles`     | Standard and custom user roles                               |

### Resources

Call routing:

| Resource                                      | Manages                                                             | App scopes       |
|-----------------------------------------------|---------------------------------------------------------------------|------------------|
| `ringcentral_call_queue`                      | A call queue: name, number, settings, members                       | `EditAccounts`, `EditExtensions` |
| `ringcentral_call_queue_overflow`             | Which queues take a queue's overflow calls                          | `EditExtensions` |
| `ringcentral_ivr_menu`                        | An IVR menu: prompt and key press actions                           | `EditAccounts`   |
| `ringcentral_ivr_prompt`                      | An IVR prompt uploaded from a local audio file                      | `EditAccounts`   |
| `ringcentral_business_hours`                  | Business hours of the company or of one extension                   | `EditExtensions` |
| `ringcentral_default_answering_rule`          | The built-in business hours and after hours rule of an extension, including queue routing, forwarding, voicemail and greetings | `EditExtensions` |
| `ringcentral_answering_rule`                  | A custom call handling rule of one extension, with the same routing blocks | `EditExtensions` |
| `ringcentral_company_default_answering_rule`  | The built-in business hours and after hours rule of the company     | `EditAccounts`   |
| `ringcentral_company_answering_rule`          | A custom company call handling rule                                 | `EditAccounts`   |
| `ringcentral_forwarding_number`               | A forwarding number of an extension                                 | `EditExtensions` |
| `ringcentral_greeting`                        | A custom greeting of an extension uploaded from a local audio file  | `EditExtensions` |

People and access:

| Resource                               | Manages                                                              | App scopes       |
|----------------------------------------|----------------------------------------------------------------------|------------------|
| `ringcentral_user`                     | A user, created by the provider, with a guarded delete               | `EditAccounts`, `EditExtensions` |
| `ringcentral_extension`                | Settings of an existing extension (never creates or deletes)         | `EditExtensions` |
| `ringcentral_user_role`                | A custom user role and its permissions                               | `RoleManagement` |
| `ringcentral_extension_roles`          | The roles assigned to one user                                       | `RoleManagement` |
| `ringcentral_caller_id`                | Outbound caller ID settings of an extension                          | `EditExtensions` |
| `ringcentral_phone_number_assignment`  | Which extension a phone number the account already owns belongs to   | `EditAccounts`   |

Account structure:

| Resource                               | Manages                                                              | App scopes       |
|----------------------------------------|----------------------------------------------------------------------|------------------|
| `ringcentral_site`                     | A site of a multi-site account and its top IVR menu                  | `EditAccounts`, `EditExtensions` |
| `ringcentral_call_monitoring_group`    | A call monitoring group and its members                              | `EditExtensions` |
| `ringcentral_paging_group_members`     | The users and devices of an existing paging group                    | `EditAccounts`   |
| `ringcentral_emergency_location`       | A company emergency response location                                | `EditAccounts`   |
| `ringcentral_custom_field`             | A custom field definition                                            | `EditAccounts`   |
| `ringcentral_message_template`         | A company message template                                           | `EditAccounts`   |
| `ringcentral_call_recording_settings`  | The account's on demand and automatic call recording settings        | `EditAccounts`   |

Every resource can be imported with an `import {}` block. Each resource page shows the id to use.

`RoleManagement` is a scope RingCentral grants on request.

### Choices worth knowing

- **Deleting a user is guarded.** `ringcentral_user` creates users, which needs a free licence on the account.
  Destroying one only disables the user unless `allow_delete = true` is set, because deleting a user frees a paid
  licence and loses the user's voicemail. `ringcentral_extension` stays adopt-only and never creates or deletes.
- **Destroying a call queue, an IVR menu or a site deletes it.** Use `lifecycle { prevent_destroy = true }` on
  anything you cannot afford to lose.
- **Things that always exist are adopted, not created.** Business hours, the built-in answering rules, caller ID,
  assigned roles and call recording settings are overwritten on create and left as they are on destroy.
- **A phone number is never taken from another extension by accident.** Assigning a number that another
  extension holds needs `allow_reassign = true`. Destroying an assignment leaves the number where it is, since
  the API cannot return a number to the inventory.
- **Audio is uploaded once.** A changed file replaces the prompt or uploads a new greeting. RingCentral has no
  call to delete a custom greeting, so destroying one only removes it from state.
- **Unset means unmanaged.** Optional blocks such as queue members, the routing blocks of a rule, an IVR prompt
  or IVR actions are left alone when they are not set. Set a list to `[]` to clear it.

## What is not covered

- Ordering, porting and releasing phone numbers. Devices and phones.
- Company greetings (the API cannot read them back or delete them), the missed call settings of a rule, and
  the key press actions of a site IVR.
- The list of extensions that are recorded automatically (the API does not return what it needs to be kept in
  step).
- Park locations, shared lines, paging groups themselves (only their members), and the emergency address
  auto update maps (networks, switches, wireless points).
- RingCentral Video, messaging, fax, analytics and contact center.

## Rate limits

RingCentral limits requests per user in groups (Light, Medium, Heavy, Auth). The provider reads the rate limit
headers of each answer, waits when a group is used up, and waits out the penalty after an `HTTP 429` before trying
again. A large plan can therefore pause for up to a minute at a time. Reading phone numbers and changing queue
members are in the Heavy group (10 requests a minute by default). The phone number list is read once per run
and shared by all phone number assignments and the phone numbers data source.

## Development

Requirements: Go, and either OpenTofu or Terraform on the `PATH`.

```shell
make test      # unit tests against an in-process mock of the RingCentral API, no credentials needed
make generate  # format examples and regenerate docs/
make lint
```

The test suite never talks to RingCentral. `internal/rcmock` is a small stand-in for the API filled with invented
data, and every resource is tested against it for create, update, import and destroy.

To try a local build against a real account, point the CLI at the build with `dev_overrides` and use data
sources only:

```hcl
# dev.tfrc
provider_installation {
  dev_overrides {
    "smith-system/ringcentral" = "/path/to/the/directory/holding/the/built/binary"
  }
  direct {}
}
```

```shell
go build -o terraform-provider-ringcentral .
TF_CLI_CONFIG_FILE=dev.tfrc tofu plan
```

## License

[MPL-2.0](LICENSE)
