package apiClient

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The credentials file every case reads. Each source has its own keys and workspace, so a result
// shows which source each value came from.
const precedenceCredentialsFile = `
default:
  accessKey: DEFAULT-AK
  secretKey: DEFAULT-SK
  workspace: default.example.com
work:
  accessKey: WORK-AK
  secretKey: WORK-SK
  workspace: work.example.com
other:
  accessKey: OTHER-AK
  secretKey: OTHER-SK
  workspace: other.example.com
keysonly:
  accessKey: KEYSONLY-AK
  secretKey: KEYSONLY-SK
`

type precedenceEnv struct {
	accessKey, secretKey, workspace string
	profile                         string // TURBOT_PROFILE
}

func apiUrl(host string) string {
	return "https://" + host + "/api/latest/graphql"
}

// setupPrecedence writes the credentials file, points the provider at it and sets the
// environment to exactly env, so a case never reads what the machine running it has set.
func setupPrecedence(t *testing.T, env precedenceEnv) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "credentials.yml")
	assert.NoError(t, os.WriteFile(file, []byte(precedenceCredentialsFile), 0o600))
	t.Setenv("TURBOT_SHARED_CREDENTIALS_FILE", file)
	t.Setenv("TURBOT_ACCESS_KEY", env.accessKey)
	t.Setenv("TURBOT_SECRET_KEY", env.secretKey)
	t.Setenv("TURBOT_WORKSPACE", env.workspace)
	t.Setenv("TURBOT_PROFILE", env.profile)
}

var envKeysAndWorkspace = precedenceEnv{accessKey: "ENV-AK", secretKey: "ENV-SK", workspace: "env.example.com"}
var envKeysOnly = precedenceEnv{accessKey: "ENV-AK", secretKey: "ENV-SK"}

func TestCredentialsEachValueComesFromItsOwnSource(t *testing.T) {
	tests := []struct {
		name   string
		env    precedenceEnv
		config ClientConfig
		want   ClientCredentials // the workspace as the host the provider connects to
	}{
		// setups that use one source only connect as before
		{
			name:   "block only",
			config: ClientConfig{Credentials: ClientCredentials{"BLOCK-AK", "BLOCK-SK", "block.example.com"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "block.example.com"},
		},
		{
			name: "environment only",
			env:  envKeysAndWorkspace,
			want: ClientCredentials{"ENV-AK", "ENV-SK", "env.example.com"},
		},
		{
			name: "default profile only",
			want: ClientCredentials{"DEFAULT-AK", "DEFAULT-SK", "default.example.com"},
		},
		{
			name:   "profile named in the block only",
			config: ClientConfig{Profile: "work"},
			want:   ClientCredentials{"WORK-AK", "WORK-SK", "work.example.com"},
		},
		{
			name: "TURBOT_PROFILE only",
			env:  precedenceEnv{profile: "other"},
			want: ClientCredentials{"OTHER-AK", "OTHER-SK", "other.example.com"},
		},
		{
			name: "environment keys with no workspace fall to the default profile, as before",
			env:  envKeysOnly,
			want: ClientCredentials{"DEFAULT-AK", "DEFAULT-SK", "default.example.com"},
		},
		{
			name:   "the profile named in the block beats the environment",
			env:    envKeysAndWorkspace,
			config: ClientConfig{Profile: "work"},
			want:   ClientCredentials{"WORK-AK", "WORK-SK", "work.example.com"},
		},
		{
			name: "the environment beats TURBOT_PROFILE",
			env:  precedenceEnv{accessKey: "ENV-AK", secretKey: "ENV-SK", workspace: "env.example.com", profile: "other"},
			want: ClientCredentials{"ENV-AK", "ENV-SK", "env.example.com"},
		},
		{
			name:   "a full block beats everything else",
			env:    precedenceEnv{accessKey: "ENV-AK", secretKey: "ENV-SK", workspace: "env.example.com", profile: "other"},
			config: ClientConfig{Profile: "work", Credentials: ClientCredentials{"BLOCK-AK", "BLOCK-SK", "block.example.com"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "block.example.com"},
		},

		// a workspace in the block wins, and the keys come from the next source
		{
			name:   "block workspace, keys and workspace in the environment",
			env:    envKeysAndWorkspace,
			config: ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"ENV-AK", "ENV-SK", "block.example.com"},
		},
		{
			name:   "block workspace, keys only in the environment",
			env:    envKeysOnly,
			config: ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"ENV-AK", "ENV-SK", "block.example.com"},
		},
		{
			name:   "block workspace, default profile",
			config: ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"DEFAULT-AK", "DEFAULT-SK", "block.example.com"},
		},
		{
			name:   "block workspace, profile named in the block",
			config: ClientConfig{Profile: "work", Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"WORK-AK", "WORK-SK", "block.example.com"},
		},
		{
			name:   "block workspace, profile named in the block that holds no workspace",
			config: ClientConfig{Profile: "keysonly", Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"KEYSONLY-AK", "KEYSONLY-SK", "block.example.com"},
		},
		{
			name:   "block workspace, profile in TURBOT_PROFILE",
			env:    precedenceEnv{profile: "other"},
			config: ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"OTHER-AK", "OTHER-SK", "block.example.com"},
		},
		{
			name:   "block workspace, profile named in the block beats environment keys",
			env:    envKeysAndWorkspace,
			config: ClientConfig{Profile: "work", Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"WORK-AK", "WORK-SK", "block.example.com"},
		},
		{
			name:   "block workspace, environment keys beat TURBOT_PROFILE",
			env:    precedenceEnv{accessKey: "ENV-AK", secretKey: "ENV-SK", profile: "other"},
			config: ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}},
			want:   ClientCredentials{"ENV-AK", "ENV-SK", "block.example.com"},
		},

		// a profile with no workspace leaves the workspace to the next source
		{
			name:   "profile named in the block holds no workspace, the environment has one",
			env:    precedenceEnv{workspace: "env.example.com"},
			config: ClientConfig{Profile: "keysonly"},
			want:   ClientCredentials{"KEYSONLY-AK", "KEYSONLY-SK", "env.example.com"},
		},
		{
			name:   "profile named in the block holds no workspace, the default profile has one",
			config: ClientConfig{Profile: "keysonly"},
			want:   ClientCredentials{"KEYSONLY-AK", "KEYSONLY-SK", "default.example.com"},
		},
		{
			name:   "block keys, profile named in the block holds no workspace, the environment has one",
			env:    precedenceEnv{workspace: "env.example.com"},
			config: ClientConfig{Profile: "keysonly", Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "env.example.com"},
		},

		// keys in the block with no workspace: the keys stay, the workspace comes from the next source
		{
			name:   "block keys, workspace from the environment",
			env:    envKeysAndWorkspace,
			config: ClientConfig{Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "env.example.com"},
		},
		{
			name:   "block keys, workspace from the default profile",
			config: ClientConfig{Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "default.example.com"},
		},
		{
			name:   "block keys, workspace from the profile named in the block",
			env:    envKeysAndWorkspace,
			config: ClientConfig{Profile: "work", Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "work.example.com"},
		},
		{
			name:   "block keys, workspace from the profile in TURBOT_PROFILE",
			env:    precedenceEnv{profile: "other"},
			config: ClientConfig{Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			want:   ClientCredentials{"BLOCK-AK", "BLOCK-SK", "other.example.com"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setupPrecedence(t, test.env)
			got, err := GetCredentials(test.config)
			if !assert.NoError(t, err) {
				return
			}
			assert.Equal(t, test.want.AccessKey, got.AccessKey)
			assert.Equal(t, test.want.SecretKey, got.SecretKey)
			assert.Equal(t, apiUrl(test.want.Workspace), got.Workspace)
		})
	}
}

func TestCredentialsErrors(t *testing.T) {
	tests := []struct {
		name    string
		env     precedenceEnv
		config  ClientConfig
		wantErr string
	}{
		{
			name:    "access_key without secret_key",
			config:  ClientConfig{Credentials: ClientCredentials{AccessKey: "BLOCK-AK", Workspace: "block.example.com"}},
			wantErr: "sets access_key but not secret_key",
		},
		{
			name:    "secret_key without access_key",
			config:  ClientConfig{Credentials: ClientCredentials{SecretKey: "BLOCK-SK", Workspace: "block.example.com"}},
			wantErr: "sets secret_key but not access_key",
		},
		{
			name:    "one key in the block is not completed from a full environment",
			env:     envKeysAndWorkspace,
			config:  ClientConfig{Credentials: ClientCredentials{AccessKey: "BLOCK-AK"}},
			wantErr: "sets access_key but not secret_key",
		},
		{
			name:    "one key in the block is not completed from a profile",
			config:  ClientConfig{Profile: "work", Credentials: ClientCredentials{SecretKey: "BLOCK-SK"}},
			wantErr: "sets secret_key but not access_key",
		},
		{
			name:    "block keys and no workspace anywhere",
			config:  ClientConfig{Profile: "", Credentials: ClientCredentials{AccessKey: "BLOCK-AK", SecretKey: "BLOCK-SK"}},
			env:     precedenceEnv{profile: "keysonly"},
			wantErr: "no workspace",
		},
		{
			name:    "profile named in the block does not exist",
			env:     envKeysAndWorkspace,
			config:  ClientConfig{Profile: "missing"},
			wantErr: "failed to load all credentials for profile missing",
		},
		{
			name:    "profile named in the block holds no workspace and nothing else gives one",
			env:     precedenceEnv{profile: "keysonly"},
			config:  ClientConfig{Profile: "keysonly"},
			wantErr: "no workspace",
		},
		{
			name:    "block workspace and a profile without keys",
			config:  ClientConfig{Profile: "missing", Credentials: ClientCredentials{Workspace: "block.example.com"}},
			wantErr: "failed to load all credentials for profile missing",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setupPrecedence(t, test.env)
			_, err := GetCredentials(test.config)
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), test.wantErr)
			}
		})
	}
}

// With no credentials file and nothing set, the provider stops rather than connecting somewhere.
func TestCredentialsNothingSet(t *testing.T) {
	setupPrecedence(t, precedenceEnv{})
	t.Setenv("TURBOT_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "absent.yml"))
	_, err := GetCredentials(ClientConfig{})
	assert.Error(t, err)
	_, err = GetCredentials(ClientConfig{Credentials: ClientCredentials{Workspace: "block.example.com"}})
	assert.Error(t, err, "a workspace alone is no credentials")
}

// credentials_file in the block beats TURBOT_SHARED_CREDENTIALS_FILE.
func TestCredentialsFileInBlockBeatsEnvironment(t *testing.T) {
	setupPrecedence(t, precedenceEnv{})
	file := filepath.Join(t.TempDir(), "mine.yml")
	assert.NoError(t, os.WriteFile(file, []byte("default:\n  accessKey: MINE-AK\n  secretKey: MINE-SK\n  workspace: mine.example.com\n"), 0o600))
	got, err := GetCredentials(ClientConfig{CredentialsPath: file})
	assert.NoError(t, err)
	assert.Equal(t, "MINE-AK", got.AccessKey)
	assert.Equal(t, apiUrl("mine.example.com"), got.Workspace)
}
