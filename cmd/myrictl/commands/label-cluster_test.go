// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/myriplane/config"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.izuma.io/conftagz"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

type labelClusterMockServer struct {
	clusterspec.UnimplementedClusterServiceServer

	clusters          []*apiobjects.Cluster
	validateModify    func(*clusterspec.ModifyClusterRequest) error
	modifyShouldError bool
}

func (m *labelClusterMockServer) ListClusters(_ context.Context, _ *clusterspec.ListClustersRequest) (*clusterspec.ListClustersResponse, error) {
	return &clusterspec.ListClustersResponse{Clusters: m.clusters}, nil
}

func (m *labelClusterMockServer) ModifyCluster(_ context.Context, req *clusterspec.ModifyClusterRequest) (*clusterspec.ModifyClusterResponse, error) {
	if m.modifyShouldError {
		return nil, status.Error(codes.Internal, "mock server error")
	}
	if m.validateModify != nil {
		if err := m.validateModify(req); err != nil {
			return nil, err
		}
	}
	return &clusterspec.ModifyClusterResponse{
		Status:    "ok",
		ClusterId: req.ClusterId,
	}, nil
}

// startLabelClusterGRPCServer wires the mock and returns the server URL + cleanup.
func startLabelClusterGRPCServer(t *testing.T, srv *labelClusterMockServer) (string, func()) {
	t.Helper()
	cert, err := generateTestCertificate()
	require.NoError(t, err)
	register := func(g *grpc.Server) {
		clusterspec.RegisterClusterServiceServer(g, srv)
	}
	return SetupGRPCTestServer(t, cert, register, true)
}

// ── test config helper ────────────────────────────────────────────────────────

func setupLabelClusterTestConfig(t *testing.T) (*config.CtlConfig, *config.CtlRunOpts) {
	t.Helper()

	tmpDir, err := os.MkdirTemp("", "label-cluster-*")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(tmpDir) })

	cfgPath := filepath.Join(tmpDir, "config.yaml")
	origPath := config.GetCtlConfigFiles().ConfPath
	t.Cleanup(func() { config.GetCtlConfigFiles().ConfPath = origPath })
	config.GetCtlConfigFiles().ConfPath = cfgPath

	rootCmd := &cobra.Command{Use: "root"}
	conftagz.RegisterCobraCmd("root", rootCmd)

	conf := &config.CtlConfig{
		APIUrl:             "https://test.invalid",
		InsecureSkipVerify: true,
		Debug:              true,
		TokenAdmin:         "admin-token",
		Auths: []config.ProviderLogin{{
			Provider:  "keycloak",
			LoginType: "password",
			Token:     "user-token",
			UserName:  "test-user",
		}},
	}

	require.NoError(t, os.MkdirAll(filepath.Dir(cfgPath), 0755))
	// Use correct yaml struct tags: api_url, insecure_skip_verify, debug
	require.NoError(t, os.WriteFile(cfgPath,
		[]byte("api_url: https://test.invalid\ninsecure_skip_verify: true\ndebug: true\n"), 0644))

	require.NoError(t, config.PreProcessCtlConfigFiles())
	require.NoError(t, config.PreProcessCtlConfig())
	require.NoError(t, config.ProcessCtlConfig())
	// Overwrite the global config with our test values (authoritative).
	*config.GetCtlConfig() = *conf
	// Clear any read/process errors set during ProcessCtlConfig so that
	// ReportAndExitOnInvalidConfig() does not call os.Exit in the command.
	config.SetConfigStatusReadErr(nil)
	config.SetConfigStatusProcessErr(nil)

	run := &config.CtlRunOpts{Timeout: 5, GrpcIfPossible: true}
	*config.GetCtlRuntimeConfig() = *run
	return conf, run
}

// ── parseLabelArgs unit tests (pure, no I/O) ──────────────────────────────────

func TestParseLabelArgs(t *testing.T) {
	printTestHeader("ParseLabelArgs")
	defer printTestFooter()

	tests := []struct {
		name          string
		specs         []string
		wantSet       map[string]string
		wantRemove    map[string]string
		wantErrSubstr string
	}{
		{
			name:    "single set",
			specs:   []string{"env=prod"},
			wantSet: map[string]string{"env": "prod"},
		},
		{
			name:    "multiple set",
			specs:   []string{"env=prod", "region=us-east"},
			wantSet: map[string]string{"env": "prod", "region": "us-east"},
		},
		{
			name:       "single remove (trailing dash)",
			specs:      []string{"env-"},
			wantRemove: map[string]string{"env": ""},
		},
		{
			name:       "multiple remove",
			specs:      []string{"env-", "region-"},
			wantRemove: map[string]string{"env": "", "region": ""},
		},
		{
			name:       "mixed set and remove",
			specs:      []string{"myriplane/capability-tsn=true", "old-key-"},
			wantSet:    map[string]string{"myriplane/capability-tsn": "true"},
			wantRemove: map[string]string{"old-key": ""},
		},
		{
			name:    "prefixed key (slash)",
			specs:   []string{"myriplane/capability-tsn=true"},
			wantSet: map[string]string{"myriplane/capability-tsn": "true"},
		},
		{
			name:    "value contains equals sign",
			specs:   []string{"annotation=foo=bar"},
			wantSet: map[string]string{"annotation": "foo=bar"},
		},
		{
			name:    "value is empty string",
			specs:   []string{"k="},
			wantSet: map[string]string{"k": ""},
		},
		// error cases
		{
			name:          "empty spec string",
			specs:         []string{""},
			wantErrSubstr: "empty label spec",
		},
		{
			name:          "bare key (no = and no trailing dash)",
			specs:         []string{"mykey"},
			wantErrSubstr: "invalid label spec",
		},
		{
			name:          "trailing dash with empty key",
			specs:         []string{"-"},
			wantErrSubstr: "key cannot be empty before the trailing dash",
		},
		{
			name:          "eq at position 0 (no key)",
			specs:         []string{"=value"},
			wantErrSubstr: "invalid label spec",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotSet, gotRemove, err := parseLabelArgs(tt.specs)

			if tt.wantErrSubstr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErrSubstr)
				return
			}

			require.NoError(t, err)
			if tt.wantSet != nil {
				assert.Equal(t, tt.wantSet, gotSet)
			} else {
				assert.Empty(t, gotSet)
			}
			if tt.wantRemove != nil {
				assert.Equal(t, tt.wantRemove, gotRemove)
			} else {
				assert.Empty(t, gotRemove)
			}
		})
	}
}

// ── gRPC path tests ───────────────────────────────────────────────────────────

func TestLabelClusterGRPC_SetLabel_Success(t *testing.T) {
	printTestHeader("LabelClusterGRPC_SetLabel_Success")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	clusterUUID := "uuid-cb-tokyo-1"
	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: clusterUUID, Labels: map[string]string{}},
		},
		validateModify: func(req *clusterspec.ModifyClusterRequest) error {
			assert.Equal(t, clusterUUID, req.ClusterId)
			assert.Equal(t, "true", req.Cluster.Labels["myriplane/capability-tsn"])
			return nil
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "myriplane/capability-tsn=true"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "set: myriplane/capability-tsn=true")
}

func TestLabelClusterGRPC_RemoveLabel_Success(t *testing.T) {
	printTestHeader("LabelClusterGRPC_RemoveLabel_Success")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	clusterUUID := "uuid-cb-tokyo-1"
	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{
				Name: "cb-tokyo-1",
				Uuid: clusterUUID,
				Labels: map[string]string{
					"myriplane/capability-tsn": "true",
				},
			},
		},
		validateModify: func(req *clusterspec.ModifyClusterRequest) error {
			assert.Equal(t, clusterUUID, req.ClusterId)
			// empty value = server-side delete sentinel
			assert.Equal(t, "", req.Cluster.Labels["myriplane/capability-tsn"])
			return nil
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "myriplane/capability-tsn-"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "removed: myriplane/capability-tsn")
}

func TestLabelClusterGRPC_MixedSetAndRemove(t *testing.T) {
	printTestHeader("LabelClusterGRPC_MixedSetAndRemove")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	clusterUUID := "uuid-cb-tokyo-1"
	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{
				Name:   "cb-tokyo-1",
				Uuid:   clusterUUID,
				Labels: map[string]string{"old-key": "old-val"},
			},
		},
		validateModify: func(req *clusterspec.ModifyClusterRequest) error {
			assert.Equal(t, "true", req.Cluster.Labels["new-key"])
			assert.Equal(t, "", req.Cluster.Labels["old-key"])
			return nil
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "new-key=true", "old-key-"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "set: new-key=true")
	assert.Contains(t, string(out), "removed: old-key")
}

func TestLabelClusterGRPC_ByUUID_Success(t *testing.T) {
	printTestHeader("LabelClusterGRPC_ByUUID_Success")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	clusterUUID := "some-uuid-1234"
	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: clusterUUID, Labels: map[string]string{}},
		},
		validateModify: func(req *clusterspec.ModifyClusterRequest) error {
			assert.Equal(t, clusterUUID, req.ClusterId, "should resolve UUID directly")
			return nil
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	// pass UUID as the identifier instead of cluster name
	err := cmdLabelCluster(LabelClusterCmd, []string{clusterUUID, "env=test"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "set: env=test")
}

func TestLabelClusterGRPC_RemoveLabelNotSet_Error(t *testing.T) {
	printTestHeader("LabelClusterGRPC_RemoveLabelNotSet_Error")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	srv := &labelClusterMockServer{
		// cluster has NO labels at all
		clusters: []*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: "uuid-1", Labels: map[string]string{}},
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "missing-key-"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing to remove")
}

func TestLabelClusterGRPC_ClusterNotFound_Error(t *testing.T) {
	printTestHeader("LabelClusterGRPC_ClusterNotFound_Error")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{Name: "other-cluster", Uuid: "uuid-other"},
		},
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"nonexistent-cluster", "env=prod"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestLabelClusterGRPC_ModifyServerError(t *testing.T) {
	printTestHeader("LabelClusterGRPC_ModifyServerError")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)

	srv := &labelClusterMockServer{
		clusters: []*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: "uuid-1", Labels: map[string]string{}},
		},
		modifyShouldError: true,
	}

	url, cleanup := startLabelClusterGRPCServer(t, srv)
	defer cleanup()
	conf.APIUrl = url
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "env=prod"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error modifying cluster")
}

func TestLabelClusterGRPC_BadURL_Error(t *testing.T) {
	printTestHeader("LabelClusterGRPC_BadURL_Error")
	defer printTestFooter()

	conf, _ := setupLabelClusterTestConfig(t)
	conf.APIUrl = "https://127.0.0.1:1" // nothing listening
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "env=prod"})
	require.Error(t, err)
}

// ── REST path tests ───────────────────────────────────────────────────────────

// buildLabelClusterRESTServer builds an httptest.Server that handles:
//
//	POST /api/v1/clusters/list  → returns clusterFixtures
//	POST /api/v1/clusters/modify → calls validateModify (if set), returns ok
func buildLabelClusterRESTServer(
	t *testing.T,
	clusterFixtures []*apiobjects.Cluster,
	validateModify func(body []byte) error,
) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/api/v1/clusters/list", func(w http.ResponseWriter, r *http.Request) {
		resp := &clusterspec.ListClustersResponse{Clusters: clusterFixtures}
		b, err := protojson.Marshal(resp)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/api/v1/clusters/modify", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if validateModify != nil {
			if err := validateModify(body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		var modReq clusterspec.ModifyClusterRequest
		_ = protojson.Unmarshal(body, &modReq)
		resp := &clusterspec.ModifyClusterResponse{Status: "ok", ClusterId: modReq.ClusterId}
		b, _ := protojson.Marshal(resp)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	})

	return httptest.NewServer(mux)
}

func TestLabelClusterREST_SetLabel_Success(t *testing.T) {
	printTestHeader("LabelClusterREST_SetLabel_Success")
	defer printTestFooter()

	conf, run := setupLabelClusterTestConfig(t)
	run.GrpcIfPossible = false
	*config.GetCtlRuntimeConfig() = *run

	clusterUUID := "uuid-cb-tokyo-rest"
	var capturedBody []byte

	ts := buildLabelClusterRESTServer(t,
		[]*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: clusterUUID, Labels: map[string]string{}},
		},
		func(body []byte) error { capturedBody = body; return nil },
	)
	defer ts.Close()
	conf.APIUrl = ts.URL
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "myriplane/capability-tsn=true"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "set: myriplane/capability-tsn=true")

	// reqFactory.Send uses json.Marshal (not protojson), so the key is snake_case.
	var reqMap map[string]interface{}
	require.NoError(t, json.Unmarshal(capturedBody, &reqMap))
	// Accept either snake_case (json.Marshal of struct) or camelCase (protojson.Marshal).
	clusterIdVal, ok1 := reqMap["cluster_id"]
	clusterIdValCamel, ok2 := reqMap["clusterId"]
	if ok1 {
		assert.Equal(t, clusterUUID, clusterIdVal)
	} else if ok2 {
		assert.Equal(t, clusterUUID, clusterIdValCamel)
	} else {
		t.Errorf("neither cluster_id nor clusterId found in modify request body: %v", reqMap)
	}
}

func TestLabelClusterREST_RemoveLabel_Success(t *testing.T) {
	printTestHeader("LabelClusterREST_RemoveLabel_Success")
	defer printTestFooter()

	conf, run := setupLabelClusterTestConfig(t)
	run.GrpcIfPossible = false
	*config.GetCtlRuntimeConfig() = *run

	clusterUUID := "uuid-cb-tokyo-rest"
	ts := buildLabelClusterRESTServer(t,
		[]*apiobjects.Cluster{
			{
				Name:   "cb-tokyo-1",
				Uuid:   clusterUUID,
				Labels: map[string]string{"myriplane/capability-tsn": "true"},
			},
		},
		nil,
	)
	defer ts.Close()
	conf.APIUrl = ts.URL
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "myriplane/capability-tsn-"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	assert.Contains(t, string(out), "removed: myriplane/capability-tsn")
}

func TestLabelClusterREST_MultipleLabels_Success(t *testing.T) {
	printTestHeader("LabelClusterREST_MultipleLabels_Success")
	defer printTestFooter()

	conf, run := setupLabelClusterTestConfig(t)
	run.GrpcIfPossible = false
	*config.GetCtlRuntimeConfig() = *run

	clusterUUID := "uuid-multi"
	var capturedBody []byte

	ts := buildLabelClusterRESTServer(t,
		[]*apiobjects.Cluster{
			{Name: "cb-tokyo-1", Uuid: clusterUUID, Labels: map[string]string{}},
		},
		func(body []byte) error { capturedBody = body; return nil },
	)
	defer ts.Close()
	conf.APIUrl = ts.URL
	*config.GetCtlConfig() = *conf

	oldOut, r, w := labelTestCaptureStdout()
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "env=prod", "region=us-east"})
	_ = w.Close()
	os.Stdout = oldOut
	out, _ := io.ReadAll(r)

	require.NoError(t, err)
	output := string(out)
	assert.Contains(t, output, "set: env=prod")
	assert.Contains(t, output, "set: region=us-east")

	// Verify both label keys made it into the JSON body
	var req map[string]interface{}
	require.NoError(t, json.Unmarshal(capturedBody, &req))
	cluster := req["cluster"].(map[string]interface{})
	labels := cluster["labels"].(map[string]interface{})
	assert.Equal(t, "prod", labels["env"])
	assert.Equal(t, "us-east", labels["region"])
}

func TestLabelClusterREST_ClusterNotFound_Error(t *testing.T) {
	printTestHeader("LabelClusterREST_ClusterNotFound_Error")
	defer printTestFooter()

	conf, run := setupLabelClusterTestConfig(t)
	run.GrpcIfPossible = false
	*config.GetCtlRuntimeConfig() = *run

	ts := buildLabelClusterRESTServer(t,
		[]*apiobjects.Cluster{
			{Name: "other-cluster", Uuid: "uuid-other"},
		},
		nil,
	)
	defer ts.Close()
	conf.APIUrl = ts.URL
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"nonexistent-cluster", "env=prod"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestLabelClusterREST_RemoveLabelNotSet_Error(t *testing.T) {
	printTestHeader("LabelClusterREST_RemoveLabelNotSet_Error")
	defer printTestFooter()

	conf, run := setupLabelClusterTestConfig(t)
	run.GrpcIfPossible = false
	*config.GetCtlRuntimeConfig() = *run

	ts := buildLabelClusterRESTServer(t,
		[]*apiobjects.Cluster{
			// cluster has no labels
			{Name: "cb-tokyo-1", Uuid: "uuid-1", Labels: map[string]string{}},
		},
		nil,
	)
	defer ts.Close()
	conf.APIUrl = ts.URL
	*config.GetCtlConfig() = *conf

	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "missing-key-"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nothing to remove")
}

// ── cobra Args validation ─────────────────────────────────────────────────────

func TestLabelClusterCmd_TooFewArgs(t *testing.T) {
	printTestHeader("LabelClusterCmd_TooFewArgs")
	defer printTestFooter()

	// MinimumNArgs(2): only the cluster name, no label spec → cobra should reject
	err := LabelClusterCmd.Args(LabelClusterCmd, []string{"cb-tokyo-1"})
	require.Error(t, err)
}

func TestLabelClusterCmd_NoArgs(t *testing.T) {
	printTestHeader("LabelClusterCmd_NoArgs")
	defer printTestFooter()

	err := LabelClusterCmd.Args(LabelClusterCmd, []string{})
	require.Error(t, err)
}

// ── invalid label spec through cmdLabelCluster ────────────────────────────────

func TestCmdLabelCluster_InvalidSpec_BareKey(t *testing.T) {
	printTestHeader("CmdLabelCluster_InvalidSpec_BareKey")
	defer printTestFooter()

	setupLabelClusterTestConfig(t)

	// "mykey" — no '=' and no trailing '-' → invalid
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "mykey"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid label spec")
}

func TestCmdLabelCluster_InvalidSpec_EmptyKey(t *testing.T) {
	printTestHeader("CmdLabelCluster_InvalidSpec_EmptyKey")
	defer printTestFooter()

	setupLabelClusterTestConfig(t)

	// "-" → trailing dash with empty key
	err := cmdLabelCluster(LabelClusterCmd, []string{"cb-tokyo-1", "-"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "key cannot be empty")
}

// ── stdout capture helper (local to this file) ────────────────────────────────

// labelTestCaptureStdout redirects os.Stdout to a pipe and returns
// (original, readEnd, writeEnd).  Callers must call w.Close() then io.ReadAll(r).
func labelTestCaptureStdout() (orig *os.File, r *os.File, w *os.File) {
	orig = os.Stdout
	r, w, _ = os.Pipe()
	os.Stdout = w
	return orig, r, w
}
