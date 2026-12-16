
Installing The Provider
-----------------------

Full details on installing terraform providers may be found using following links:  [installing a plugin](https://www.terraform.io/docs/plugins/basics.html#installing-a-plugin) and [plugin discovery](https://www.terraform.io/docs/extend/how-terraform-works.html#discovery).

Credentials
-----------
Assuming you have a credentials file (default location `~/.config/turbot/credentials.yml`), the terraform provider will use the default profile credentials if no other credentials are passed.

Each value (access key, secret key and workspace) is looked up on its own. A value in the provider config always wins for the argument it sets. A profile that holds no workspace leaves the workspace to the next source. What the config leaves out comes from the first of these that has it:
 1) the profile named by `profile` in the provider config (and optionally a path to the credentials file in `credentials_file`)
 2) environment variables (`TURBOT_ACCESS_KEY` and `TURBOT_SECRET_KEY` together, and `TURBOT_WORKSPACE`). When the provider config sets no `workspace`, the keys count as set only if `TURBOT_WORKSPACE` is set too; otherwise they are skipped and the next source is used
 3) the profile named by the `TURBOT_PROFILE` environment variable, else the default profile

The credentials file is the `credentials_file` argument, else the `TURBOT_SHARED_CREDENTIALS_FILE` environment variable, else `~/.config/turbot/credentials.yml`.

The access key and the secret key always come from the same source. A provider config with only one of them is an error.

#####Provider config - credentials values
```
provider "turbot" {
  access_key     = "xxxxxxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
  secret_key = "xxxxxxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
  workspace         = "https://bananaman-turbot.putney.turbot.io"
}
```
#####Environment Variables
```
export TURBOT_SECRET_KEY=xxxxxxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx  
export TURBOT_ACCESS_KEY=xxxxxxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
export TURBOT_WORKSPACE=https://bananaman-turbot.putney.turbot.io
```

#####Provider config - profile

```
provider "turbot" {
  profile = bananaman
}
```
