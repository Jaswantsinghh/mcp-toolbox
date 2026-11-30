// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package alloydbainl

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"cloud.google.com/go/alloydbconn"
	"github.com/googleapis/mcp-toolbox/internal/testutils"
	"github.com/googleapis/mcp-toolbox/tests"
	"github.com/jackc/pgx/v5"
)

func TestAlloyDBAINLListTools(t *testing.T) {
	sourceConfig := getAlloyDBAINLVars(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	toolsFile := getAINLToolsConfig(sourceConfig)

	cmd, cleanup, err := tests.StartCmd(ctx, toolsFile)
	if err != nil {
		t.Fatalf("command initialization returned an error: %s", err)
	}
	defer cleanup()

	waitCtx, cancelWait := context.WithTimeout(ctx, 10*time.Second)
	defer cancelWait()
	out, err := testutils.WaitForString(waitCtx, regexp.MustCompile(`Server ready to serve`), cmd.Out)
	if err != nil {
		t.Logf("toolbox command logs: \n%s", out)
		t.Fatalf("toolbox didn't start successfully: %s", err)
	}

	// Verify list of tools
	expectedTools := []tests.MCPToolManifest{
		{
			Name:        "my-simple-tool",
			Description: "Simple tool to test end to end functionality.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{
						"description": "The natural language question to ask.",
						"type":        "string",
					},
				},
				"required": []any{"question"},
			},
		},
		{
			Name:        "my-auth-tool",
			Description: "Tool to test authenticated parameters.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{
						"description": "The natural language question to ask.",
						"type":        "string",
					},
					"email": map[string]any{
						"description": "user email",
						"type":        "string",
					},
				},
				"required": []any{"question", "email"},
			},
		},
		{
			Name:        "my-auth-required-tool",
			Description: "Tool to test auth required invocation.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{
						"description": "The natural language question to ask.",
						"type":        "string",
					},
				},
				"required": []any{"question"},
			},
		},
	}

	tests.RunMCPToolsListMethod(t, expectedTools)
}

func TestAlloyDBAINLCallTool(t *testing.T) {
	sourceConfig := getAlloyDBAINLVars(t)
	requireNLConfig(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	toolsFile := getAINLToolsConfig(sourceConfig)

	cmd, cleanup, err := tests.StartCmd(ctx, toolsFile)
	if err != nil {
		t.Fatalf("command initialization returned an error: %s", err)
	}
	defer cleanup()

	waitCtx, cancelWait := context.WithTimeout(ctx, 10*time.Second)
	defer cancelWait()
	out, err := testutils.WaitForString(waitCtx, regexp.MustCompile(`Server ready to serve`), cmd.Out)
	if err != nil {
		t.Logf("toolbox command logs: \n%s", out)
		t.Fatalf("toolbox didn't start successfully: %s", err)
	}

	idToken, err := tests.GetGoogleIdToken(t)
	if err != nil {
		t.Fatalf("error getting Google ID token: %s", err)
	}

	invokeTcs := []struct {
		name           string
		toolName       string
		args           map[string]any
		requestHeader  map[string]string
		want           string
		wantRe         string
		isErr          bool
		wantStatusCode int
	}{
		{
			name:     "invoke my-simple-tool",
			toolName: "my-simple-tool",
			args:     map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			// The model picks the column alias, so match any single column set to 1.
			wantRe: `^\{"execute_nl_query":\{"[^"]+":1\}\}$`,
			isErr:  false,
		},
		{
			name:          "Invoke my-auth-tool with auth token",
			toolName:      "my-auth-tool",
			args:          map[string]any{"question": "can you show me the name of this user?"},
			requestHeader: map[string]string{"my-google-auth_token": idToken},
			want:          "{\"execute_nl_query\":{\"name\":\"Alice\"}}",
			isErr:         false,
		},
		{
			name:          "Invoke my-auth-tool with invalid auth token",
			toolName:      "my-auth-tool",
			args:          map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			requestHeader: map[string]string{"my-google-auth_token": "INVALID_TOKEN"},
			isErr:         true,
		},
		{
			name:     "Invoke my-auth-tool without auth token",
			toolName: "my-auth-tool",
			args:     map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			isErr:    true,
		},
		{
			name:          "Invoke my-auth-required-tool with auth token",
			toolName:      "my-auth-required-tool",
			args:          map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			requestHeader: map[string]string{"my-google-auth_token": idToken},
			isErr:         false,
			wantRe:        `^\{"execute_nl_query":\{"[^"]+":1\}\}$`,
		},
		{
			name:           "Invoke my-auth-required-tool with invalid auth token",
			toolName:       "my-auth-required-tool",
			args:           map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			requestHeader:  map[string]string{"my-google-auth_token": "INVALID_TOKEN"},
			isErr:          true,
			wantStatusCode: 401,
		},
		{
			name:           "Invoke my-auth-required-tool without auth token",
			toolName:       "my-auth-required-tool",
			args:           map[string]any{"question": "SELECT the integer 1 and explicitly alias the output column as 'number_one'"},
			isErr:          true,
			wantStatusCode: 401,
		},
		{
			name:     "Invoke invalid tool",
			toolName: "foo",
			args:     map[string]any{},
			isErr:    true,
		},
		{
			name:     "Invoke my-auth-tool without parameters",
			toolName: "my-auth-tool",
			args:     map[string]any{},
			isErr:    true,
		},
	}

	for _, tc := range invokeTcs {
		t.Run(tc.name, func(t *testing.T) {
			statusCode, mcpResp, err := tests.InvokeMCPTool(t, tc.toolName, tc.args, tc.requestHeader)
			if err != nil {
				t.Fatalf("native error executing %s: %s", tc.toolName, err)
			}

			expectedStatus := tc.wantStatusCode
			if expectedStatus == 0 {
				expectedStatus = http.StatusOK
			}
			if statusCode != expectedStatus {
				t.Fatalf("expected status %d, got %d", expectedStatus, statusCode)
			}

			if tc.isErr {
				if mcpResp.Error == nil && !mcpResp.Result.IsError {
					t.Fatalf("expected error result or JSON-RPC error, got success")
				}
			} else {
				if mcpResp.Error != nil {
					t.Fatalf("expected success, got JSON-RPC error: %v", mcpResp.Error)
				}
				if mcpResp.Result.IsError {
					t.Fatalf("expected success result, got tool error: %v", mcpResp.Result)
				}
				if len(mcpResp.Result.Content) == 0 {
					t.Fatalf("expected at least one content item, got none")
				}
				got := mcpResp.Result.Content[0].Text
				if tc.wantRe != "" {
					if !regexp.MustCompile(tc.wantRe).MatchString(got) {
						t.Fatalf("unexpected value: got %q, want match for %q", got, tc.wantRe)
					}
				} else if got != tc.want {
					t.Fatalf("unexpected value: got %q, want %q", got, tc.want)
				}
			}
		})
	}
}

var (
	AlloyDBAINLSourceType = "alloydb-postgres"
	AlloyDBAINLToolType   = "alloydb-ai-nl"
	AlloyDBAINLProject    = os.Getenv("ALLOYDB_AI_NL_PROJECT")
	AlloyDBAINLRegion     = os.Getenv("ALLOYDB_AI_NL_REGION")
	AlloyDBAINLCluster    = os.Getenv("ALLOYDB_AI_NL_CLUSTER")
	AlloyDBAINLInstance   = os.Getenv("ALLOYDB_AI_NL_INSTANCE")
	AlloyDBAINLDatabase   = os.Getenv("ALLOYDB_AI_NL_DATABASE")
	AlloyDBAINLUser       = os.Getenv("ALLOYDB_AI_NL_USER")
	AlloyDBAINLPass       = os.Getenv("ALLOYDB_AI_NL_PASS")
)

// AlloyDBAINLConfig is the AlloyDB AI natural language configuration the tools
// use. The tests don't create it: it is provisioned out of band on the test
// instance, together with the schema and context it is registered against.
// requireNLConfig checks it exists so a missing config fails with a clear
// message instead of an opaque tool error.
const AlloyDBAINLConfig = "my_nl_config"

// requireNLConfig fails the test if AlloyDBAINLConfig doesn't exist on the
// test instance. It only reads the catalog, so it doesn't change shared state.
func requireNLConfig(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	dialer, err := alloydbconn.NewDialer(ctx, alloydbconn.WithDefaultDialOptions(alloydbconn.WithPublicIP()))
	if err != nil {
		t.Fatalf("unable to create AlloyDB dialer: %s", err)
	}
	defer dialer.Close()

	config, err := pgx.ParseConfig(fmt.Sprintf("dbname=%s sslmode=disable", AlloyDBAINLDatabase))
	if err != nil {
		t.Fatalf("unable to parse connection config: %s", err)
	}
	config.User = AlloyDBAINLUser
	config.Password = AlloyDBAINLPass
	instanceURI := fmt.Sprintf("projects/%s/locations/%s/clusters/%s/instances/%s", AlloyDBAINLProject, AlloyDBAINLRegion, AlloyDBAINLCluster, AlloyDBAINLInstance)
	config.DialFunc = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.Dial(ctx, instanceURI)
	}

	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatalf("unable to connect to the AlloyDB AI NL test instance: %s", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM alloydb_ai_nl.g_magic_configuration WHERE configuration_id = $1)", AlloyDBAINLConfig).Scan(&exists)
	if err != nil {
		t.Fatalf("unable to look up natural language configuration %q: %s", AlloyDBAINLConfig, err)
	}
	if !exists {
		t.Fatalf("natural language configuration %q does not exist on %s; it must be provisioned on the test instance before running these tests", AlloyDBAINLConfig, instanceURI)
	}
}

func getAlloyDBAINLVars(t *testing.T) map[string]any {
	switch "" {
	case AlloyDBAINLProject:
		t.Fatal("'ALLOYDB_AI_NL_PROJECT' not set")
	case AlloyDBAINLRegion:
		t.Fatal("'ALLOYDB_AI_NL_REGION' not set")
	case AlloyDBAINLCluster:
		t.Fatal("'ALLOYDB_AI_NL_CLUSTER' not set")
	case AlloyDBAINLInstance:
		t.Fatal("'ALLOYDB_AI_NL_INSTANCE' not set")
	case AlloyDBAINLDatabase:
		t.Fatal("'ALLOYDB_AI_NL_DATABASE' not set")
	case AlloyDBAINLUser:
		t.Fatal("'ALLOYDB_AI_NL_USER' not set")
	case AlloyDBAINLPass:
		t.Fatal("'ALLOYDB_AI_NL_PASS' not set")
	}
	return map[string]any{
		"type":     AlloyDBAINLSourceType,
		"project":  AlloyDBAINLProject,
		"cluster":  AlloyDBAINLCluster,
		"instance": AlloyDBAINLInstance,
		"region":   AlloyDBAINLRegion,
		"database": AlloyDBAINLDatabase,
		"user":     AlloyDBAINLUser,
		"password": AlloyDBAINLPass,
	}
}

func getAINLToolsConfig(sourceConfig map[string]any) map[string]any {
	// Write config into a file and pass it to command
	toolsFile := map[string]any{
		"sources": map[string]any{
			"my-instance": sourceConfig,
		},
		"authServices": map[string]any{
			"my-google-auth": map[string]any{
				"type":     "google",
				"clientId": tests.ClientId,
			},
		},
		"tools": map[string]any{
			"my-simple-tool": map[string]any{
				"type":        AlloyDBAINLToolType,
				"source":      "my-instance",
				"description": "Simple tool to test end to end functionality.",
				"nlConfig":    AlloyDBAINLConfig,
			},
			"my-auth-tool": map[string]any{
				"type":        AlloyDBAINLToolType,
				"source":      "my-instance",
				"description": "Tool to test authenticated parameters.",
				"nlConfig":    AlloyDBAINLConfig,
				"nlConfigParameters": []map[string]any{
					{
						"name":        "email",
						"type":        "string",
						"description": "user email",
						"authServices": []map[string]string{
							{
								"name":  "my-google-auth",
								"field": "email",
							},
						},
					},
				},
			},
			"my-auth-required-tool": map[string]any{
				"type":        AlloyDBAINLToolType,
				"source":      "my-instance",
				"description": "Tool to test auth required invocation.",
				"nlConfig":    AlloyDBAINLConfig,
				"authRequired": []string{
					"my-google-auth",
				},
			},
		},
	}

	return toolsFile
}
