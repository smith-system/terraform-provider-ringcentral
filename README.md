# Terraform and OpenTofu provider for RingCentral

Manage a RingCentral RingEX phone system as code: call queues, IVR menus, business hours, answering rules,
custom user roles and extension settings.

This is a community provider. It is not made or supported by RingCentral.

```terraform
terraform {
  required_providers {
    ringcentral = {
      source  = "smith-system/ringcentral"
      version = "~> 0.1"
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

Version 0.1.0 is a first release. The read paths have been run against a real RingEX account. The write paths
(create, update, delete) are built from the RingCentral API reference and tested against a mock of the API, and
have not yet been run against a real account. Try a change on something unimportant first, and read the plan.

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

| Resource                             | Manages                                                    | App scopes                      |
|--------------------------------------|------------------------------------------------------------|---------------------------------|
| `ringcentral_call_queue`             | A call queue: name, number, settings, members              | `EditAccounts`, `EditExtensions` |
| `ringcentral_ivr_menu`               | An IVR menu: prompt and key press actions                  | `EditAccounts`                  |
| `ringcentral_business_hours`         | Business hours of the company or of one extension          | `EditExtensions`                |
| `ringcentral_company_answering_rule` | A custom company call handling rule                        | `EditAccounts`                  |
| `ringcentral_answering_rule`         | A custom call handling rule of one extension               | `EditExtensions`                |
| `ringcentral_user_role`              | A custom user role and its permissions                     | `RoleManagement`                |
| `ringcentral_extension`              | Settings of an existing extension (never creates or deletes) | `EditExtensions`              |

Every resource can be imported with an `import {}` block. Each resource page shows the id to use.

`RoleManagement` is a scope RingCentral grants on request.

### Choices worth knowing

- **Users are never created or deleted.** `ringcentral_extension` adopts an extension that already exists and
  manages its settings. Creating a user takes a licence, and deleting one frees a paid licence and loses the
  user's voicemail, so both stay in the admin portal. Destroying the resource only removes it from state.
- **Destroying a call queue or an IVR menu deletes it.** Both are extensions and are deleted through the
  extension API. Use `lifecycle { prevent_destroy = true }` on anything you cannot afford to lose.
- **Business hours cannot be deleted.** Creating the resource overwrites the schedule and destroying it leaves
  the schedule as it is.
- **Unset means unmanaged.** Optional blocks such as queue members, service level settings, an IVR prompt or IVR
  actions are left alone when they are not set. Set a list to `[]` to clear it.

## What is not covered

- Creating, deleting or licensing users, and assigning roles to users.
- Phone number ordering, assignment and porting. Devices and phones.
- The built-in business hours and after hours answering rules, and the forwarding, voicemail, greeting and queue
  routing settings inside a rule (ring order, hold time, wrap up time, overflow).
- IVR prompt audio upload. An `Audio` prompt refers to a prompt that is already uploaded.
- Sites, call monitoring groups, paging groups, park locations, shared lines, emergency locations, call
  recording settings, message templates and custom fields.
- RingCentral Video, messaging, fax, analytics and contact center.

## Rate limits

RingCentral limits requests per user in groups (Light, Medium, Heavy, Auth). The provider reads the rate limit
headers of each answer, waits when a group is used up, and waits out the penalty after an `HTTP 429` before trying
again. A large plan can therefore pause for up to a minute at a time. Reading phone numbers and changing queue
members are in the Heavy group (10 requests a minute by default).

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
