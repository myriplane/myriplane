// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package hooks

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alphadose/haxmap"
	"github.com/myriplane/config"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

var (
	apiInitOnce sync.Once
	testStorage = &trackingStorage{
		putCalls: make([]putCall, 0),
	}
)

func initApiObjectsOnce() {
	apiInitOnce.Do(func() {
		apiobjects.InitUtils(&apiobjects.Config{Storage: testStorage, DebugLevel: 0})
	})
}

func writeTestInternalCA(t *testing.T) (caPath string, caKeyPath string) {
	t.Helper()

	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate CA private key: %v", err)
	}

	now := time.Now()
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(now.UnixNano()),
		Subject:               pkix.Name{CommonName: "myriplane-test-internal-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("failed to create CA certificate: %v", err)
	}

	caCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	if caCertPEM == nil {
		t.Fatalf("failed to encode CA cert PEM")
	}
	caKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(caKey)})
	if caKeyPEM == nil {
		t.Fatalf("failed to encode CA key PEM")
	}

	dir := t.TempDir()
	caPath = filepath.Join(dir, "internal-ca.crt")
	caKeyPath = filepath.Join(dir, "internal-ca.key")

	if err := os.WriteFile(caPath, caCertPEM, 0o600); err != nil {
		t.Fatalf("failed to write CA cert: %v", err)
	}
	if err := os.WriteFile(caKeyPath, caKeyPEM, 0o600); err != nil {
		t.Fatalf("failed to write CA key: %v", err)
	}

	return caPath, caKeyPath
}

// dummyStorage minimally implements common.Storage for UpdateOrCreateHook to work in tests.
type dummyStorage struct{}

func (d *dummyStorage) Join(parts ...string) string { return "/" + fmt.Sprint(parts) }
func (d *dummyStorage) Get(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, errors.New("not implemented")
}
func (d *dummyStorage) GetAll(prefix string, opts ...func(*common.StoreOpts)) (map[string][]byte, error) {
	return map[string][]byte{}, nil
}
func (d *dummyStorage) Put(key string, value []byte, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) PutAll(prefix string, values map[string][]byte, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) PutObject(key string, obj common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) MutateObject(key string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	uw := &common.Unwrappable{}
	if err, dodelete := mutator(key, uw); err != nil {
		return err
	} else if dodelete {
		return nil
	}
	return nil
}
func (d *dummyStorage) MutateObjectFromIndex(basecollection string, indexkey string, indexname string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) MutateObjects(opts ...func(*common.StoreOpts)) error { return nil }
func (d *dummyStorage) MutateValue(key string, mutator common.MutateKVDataFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) PutObjects(prefix string, objs map[string]common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) GetObject(key string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (d *dummyStorage) GetObjectBytes(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (d *dummyStorage) GetObjectJson(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (d *dummyStorage) GetObjectByCollectionIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (d *dummyStorage) GetObjectByOtherIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (d *dummyStorage) GetObjects(prefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return map[string]interface{}{}, nil
}
func (d *dummyStorage) GetObjectsByIndex(collectionPrefix string, indexname, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return map[string]interface{}{}, nil
}
func (d *dummyStorage) GetObjectsByOtherIndex(indexFullPath string, indexName string, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return map[string]interface{}{}, nil
}
func (d *dummyStorage) GetKeys(prefix string, opts ...func(*common.StoreOpts)) ([]string, error) {
	return []string{}, nil
}
func (d *dummyStorage) Delete(key string, opts ...func(*common.StoreOpts)) error       { return nil }
func (d *dummyStorage) DeleteAll(prefix string, opts ...func(*common.StoreOpts)) error { return nil }
func (d *dummyStorage) MutateCollection(prefix string, mutator common.MutateCollectionFunc, opts ...func(*common.StoreOpts)) error {
	return nil
}
func (d *dummyStorage) GetInformerFactory() common.InformerFactory { return nil }

// trackingStorage tracks Put calls to verify StoreClusterToAgentMapping is called
type trackingStorage struct {
	dummyStorage
	mu       sync.Mutex
	putCalls []putCall
}

type putCall struct {
	key   string
	value []byte
}

func (t *trackingStorage) Put(key string, value []byte, opts ...func(*common.StoreOpts)) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.putCalls = append(t.putCalls, putCall{key: key, value: value})
	return nil
}

func makeK8sHook(id string, name *string, yaml string) *apiobjects.Hook {
	return &apiobjects.Hook{
		Id:    id,
		Name:  name,
		Ftype: apiobjects.HookFunctionOnNewCluster,
		Action: &apiobjects.Hook_K8SAction{K8SAction: &apiobjects.K8SAction{
			YamlDoc: yaml,
		}},
	}
}

func makeHelmHook(id string) *apiobjects.Hook {
	return &apiobjects.Hook{
		Id:    id,
		Ftype: apiobjects.HookFunctionOnNewVc,
		Action: &apiobjects.Hook_HelmAction{HelmAction: &apiobjects.HelmAction{
			Chart: "old",
		}},
	}
}

func makeScriptHook(id string) *apiobjects.Hook {
	return &apiobjects.Hook{
		Id:    id,
		Ftype: apiobjects.HookFunctionOnNewVc,
		Action: &apiobjects.Hook_ScriptAction{ScriptAction: &apiobjects.ScriptAction{
			Script:     "echo 1",
			UndoScript: "echo 0",
		}},
	}
}

func makeShellHook(id string) *apiobjects.Hook {
	return &apiobjects.Hook{
		Id:    id,
		Ftype: apiobjects.HookFunctionOnNewVc,
		Action: &apiobjects.Hook_ShellAction{ShellAction: &apiobjects.ShellAction{
			Command:     "ls",
			UndoCommand: "true",
		}},
	}
}

func TestMergeHookWithStored(t *testing.T) {
	// nil cases: current behavior returns (nil, nil)
	if out, err := mergeHookWithStored(nil, nil); err == nil || out != nil {
		t.Fatalf("expected (nil, !nil) when both inputs are nil")
	}
	stored := makeK8sHook("id1", nil, "old")
	if out, err := mergeHookWithStored(nil, stored); err != nil || out != stored {
		t.Fatalf("expected stored returned when in is nil")
	}
	in := makeK8sHook("id1", nil, "new")
	if out, err := mergeHookWithStored(in, nil); err != nil || out != in {
		t.Fatalf("expected in returned when stored is nil")
	}
	// id/type mismatch
	badId := makeK8sHook("id2", nil, "x")
	if _, err := mergeHookWithStored(badId, stored); err == nil {
		t.Fatalf("expected id mismatch error")
	}
	badType := makeHelmHook("id1")
	if _, err := mergeHookWithStored(badType, stored); err == nil {
		t.Fatalf("expected type mismatch error")
	}
	// K8S merge fields
	out, err := mergeHookWithStored(makeK8sHook("id1", nil, "newdoc"), stored)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	got := out.GetK8SAction().YamlDoc
	if got != "newdoc" {
		t.Fatalf("expected merged yaml to be 'newdoc', got %q", got)
	}
	// Script merge
	ss := &apiobjects.Hook{Id: "id3", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_ScriptAction{ScriptAction: &apiobjects.ScriptAction{Script: "A", UndoScript: "B"}}}
	ss2 := &apiobjects.Hook{Id: "id3", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_ScriptAction{ScriptAction: &apiobjects.ScriptAction{Script: "C", UndoScript: "D"}}}
	if out, err := mergeHookWithStored(ss2, ss); err != nil || out.GetScriptAction().Script != "C" || out.GetScriptAction().UndoScript != "D" {
		t.Fatalf("script merge failed")
	}
	// Shell merge
	sh := &apiobjects.Hook{Id: "id4", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_ShellAction{ShellAction: &apiobjects.ShellAction{Command: "A", UndoCommand: "B"}}}
	sh2 := &apiobjects.Hook{Id: "id4", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_ShellAction{ShellAction: &apiobjects.ShellAction{Command: "C", UndoCommand: "D"}}}
	if out, err := mergeHookWithStored(sh2, sh); err != nil || out.GetShellAction().Command != "C" || out.GetShellAction().UndoCommand != "D" {
		t.Fatalf("shell merge failed")
	}
	// Helm merge
	h := &apiobjects.Hook{Id: "id5", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_HelmAction{HelmAction: &apiobjects.HelmAction{Chart: "old"}}}
	h2 := &apiobjects.Hook{Id: "id5", Ftype: apiobjects.HookFunctionOnNewVc, Action: &apiobjects.Hook_HelmAction{HelmAction: &apiobjects.HelmAction{Chart: "new"}}}
	if out, err := mergeHookWithStored(h2, h); err != nil || out.GetHelmAction().Chart != "new" {
		t.Fatalf("helm merge failed")
	}
}

func TestRegisterHookPaths(t *testing.T) {
	m := Ctl()
	// nil hook
	if err := m.registerHook(apiobjects.HookFunctionOnNewVc, nil, false); err == nil {
		t.Fatalf("expected error when registering nil hook")
	}
	// empty id
	if err := m.registerHook(apiobjects.HookFunctionOnNewVc, &apiobjects.Hook{Id: ""}, false); err == nil {
		t.Fatalf("expected error when registering empty id")
	}
	// initialize apiobjects utils once for this package
	initApiObjectsOnce()
	good := makeK8sHook("hook-1", nil, "yaml: ok")
	if err := m.registerHook(apiobjects.HookFunctionOnNewVc, good, false); err != nil {
		t.Fatalf("unexpected error registering hook: %v", err)
	}
	// registering same without replace should error
	if err := m.registerHook(apiobjects.HookFunctionOnNewVc, good, false); err == nil {
		t.Fatalf("expected duplicate error without replace")
	}
	// replace should succeed
	if err := m.registerHook(apiobjects.HookFunctionOnNewVc, good, true); err != nil {
		t.Fatalf("unexpected error replacing hook: %v", err)
	}
}

func TestRegisterStaticHooksAndGetHooks(t *testing.T) {
	m := Ctl()
	if err := m.RegisterStaticHooks("bad_type", []*apiobjects.Hook{{Id: "x"}}); err == nil {
		t.Fatalf("expected invalid hook type error")
	}
	// nil/empty configs are no-op
	if err := m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, nil); err != nil {
		t.Fatalf("unexpected error for nil config: %v", err)
	}
	if err := m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, []*apiobjects.Hook{}); err != nil {
		t.Fatalf("unexpected error for empty config: %v", err)
	}
	// GetHooks miss
	if _, err := m.GetHooks("missing_type"); err == nil {
		t.Fatalf("expected error for missing cache")
	}
}

type fakeProvider struct {
	v          *apiobjects.VC
	c          *apiobjects.Cluster
	regCreds   string
	shouldFail bool
}

func (p *fakeProvider) GetVc() *apiobjects.VC           { return p.v }
func (p *fakeProvider) GetCluster() *apiobjects.Cluster { return p.c }
func (p *fakeProvider) GetRegistryCredentials() (string, error) {
	if p.shouldFail {
		return "", errors.New("registry credential failure")
	}
	return p.regCreds, nil
}

func TestExecuteHookVariants(t *testing.T) {
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	// Helm -> unimplemented
	if err := m.ExecuteHook(makeHelmHook("h1"), &fakeProvider{}, pr); err == nil {
		t.Fatalf("expected unimplemented for helm")
	}
	// Script -> unimplemented
	if err := m.ExecuteHook(makeScriptHook("s1"), &fakeProvider{}, pr); err == nil {
		t.Fatalf("expected unimplemented for script")
	}
	// Shell -> unimplemented
	if err := m.ExecuteHook(makeShellHook("sh1"), &fakeProvider{}, pr); err == nil {
		t.Fatalf("expected unimplemented for shell")
	}
	// K8S with no vc/cluster -> error
	k := makeK8sHook("k1", nil, "kind: List\nitems: []")
	if err := m.ExecuteHook(k, &fakeProvider{}, pr); err == nil {
		t.Fatalf("expected error for missing provider data")
	}
	// K8S with vc present, empty kubeconfig -> path enters deploy and returns errs
	vc := &apiobjects.VC{Kubeconfig: []byte{}}
	if err := m.ExecuteHook(k, &fakeProvider{v: vc}, pr); err == nil {
		t.Fatalf("expected error from deploy path")
	}
	// K8S with name "deploy-myriagent" and cluster set should attempt special branch
	// GetMyriAgentDeploymentYaml will fail early if config is not loaded (returns err)
	name := "deploy-myriagent"
	cl := &apiobjects.Cluster{Uuid: "cluster-123"}
	if err := m.ExecuteHook(makeK8sHook("k2", &name, "kind: List\\nitems: []"), &fakeProvider{c: cl}, pr); err == nil {
		t.Fatalf("expected error from myriagent branch (no config)")
	}
}

func TestExecuteHooksLoopAndIgnore(t *testing.T) {
	m := Ctl()
	// Prepare cache manually to avoid storage dependency
	cache := NewHookCache()
	cache.byIdMap.Set("a", makeK8sHook("a", nil, "kind: List\nitems: []"))
	m.cacheByFuncType.Set(apiobjects.HookFunctionOnNewTenant, cache)
	// Ignore id "a" -> nothing executed, no transcripts, no errors
	trans, errs := m.ExecuteHooks(apiobjects.HookFunctionOnNewTenant, &fakeProvider{}, map[string]struct{}{"a": {}}, nil)
	if len(trans) != 0 {
		t.Fatalf("expected no transcripts when hook is ignored")
	}
	if len(errs) != 0 {
		t.Fatalf("expected no errors when ignored")
	}
	// Non-existent type -> returns err in map
	_, errs2 := m.ExecuteHooks("missing", &fakeProvider{}, map[string]struct{}{}, nil)
	if _, ok := errs2["error"]; !ok {
		t.Fatalf("expected error entry for missing hooks type")
	}
}

func TestExecuteHooksEmptyAndSuccessPaths(t *testing.T) {
	m := Ctl()
	// empty cache for a valid type
	emptyCache := NewHookCache()
	m.cacheByFuncType.Set(apiobjects.HookFunctionOnNewVc, emptyCache)
	_, errs := m.ExecuteHooks(apiobjects.HookFunctionOnNewVc, &fakeProvider{}, map[string]struct{}{}, nil)
	if _, ok := errs["error"]; !ok {
		t.Fatalf("expected error entry for empty hooks list")
	}
	// add a hook -> ExecuteHooks should attempt execution and collect an error under hook id
	emptyCache.byIdMap.Set("h-ok", makeK8sHook("h-ok", nil, "kind: List\nitems: []"))
	trans, errs2 := m.ExecuteHooks(apiobjects.HookFunctionOnNewVc, &fakeProvider{}, map[string]struct{}{}, apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript()))
	if _, ok := trans["h-ok"]; !ok {
		t.Fatalf("expected transcript for executed hook")
	}
	if _, ok := errs2["h-ok"]; !ok {
		t.Fatalf("expected error from executed hook path")
	}
}

func TestGetHooksSuccessAndUnknownAction(t *testing.T) {
	m := Ctl()
	cache := NewHookCache()
	cache.byIdMap.Set("x1", makeHelmHook("x1"))
	cache.byIdMap.Set("x2", makeK8sHook("x2", nil, "apiVersion: v1"))
	m.cacheByFuncType.Set("custom_type", cache)
	hooks, err := m.GetHooks("custom_type")
	if err != nil || len(hooks) != 2 {
		t.Fatalf("expected two hooks, got %d, err=%v", len(hooks), err)
	}
	// Unknown action type: missing oneof -> default branch
	unknown := &apiobjects.Hook{Id: "u1", Ftype: apiobjects.HookFunctionOnNewVc}
	if err := m.ExecuteHook(unknown, &fakeProvider{}, apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())); err == nil {
		t.Fatalf("expected error for unknown action type")
	}
}

func TestRegisterDynamicHookUnimplemented(t *testing.T) {
	m := Ctl()
	if err := m.RegisterDynamicHook(apiobjects.HookFunctionOnNewVc, makeHelmHook("z1")); err == nil {
		t.Fatalf("expected unimplemented error")
	}
}

func TestBasicProviderGetters(t *testing.T) {
	vc := &apiobjects.VC{}
	cl := &apiobjects.Cluster{}
	p := &BasicProvider{Vc: vc, Cluster: cl}
	if p.GetVc() != vc || p.GetCluster() != cl {
		t.Fatalf("provider getters did not return the set values")
	}
}

func TestRegisterStaticHooksSuccess(t *testing.T) {
	m := Ctl()
	h1 := makeK8sHook("s1", nil, "kind: List\nitems: []")
	h2 := makeK8sHook("s2", nil, "kind: List\nitems: []")
	if err := m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, []*apiobjects.Hook{h1, h2}); err != nil {
		t.Fatalf("expected RegisterStaticHooks to succeed: %v", err)
	}
}

func TestMergeHookWithStored_UnknownAction(t *testing.T) {
	stored := makeK8sHook("idX", nil, "old")
	in := &apiobjects.Hook{Id: "idX", Ftype: apiobjects.HookFunctionOnNewVc}
	if _, err := mergeHookWithStored(in, stored); err == nil {
		t.Fatalf("expected error for unknown action in merge")
	}
}

func TestExecuteHookK8SClusterDeployErrors(t *testing.T) {
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	cl := &apiobjects.Cluster{Uuid: "c-1"}
	k := makeK8sHook("kC", nil, "kind: List\nitems: []")
	if err := m.ExecuteHook(k, &fakeProvider{c: cl}, pr); err == nil {
		t.Fatalf("expected error from cluster deploy path")
	}
}

func TestExecuteHooksMissingTypeWithPrinter(t *testing.T) {
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	_, errs := m.ExecuteHooks("missing", &fakeProvider{}, map[string]struct{}{}, pr)
	if _, ok := errs["error"]; !ok {
		t.Fatalf("expected error entry for missing hooks type")
	}
}

func TestExecuteHooksEmptyWithPrinter(t *testing.T) {
	m := Ctl()
	cache := NewHookCache()
	m.cacheByFuncType.Set("empty_type", cache)
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	_, errs := m.ExecuteHooks("empty_type", &fakeProvider{}, map[string]struct{}{}, pr)
	if _, ok := errs["error"]; !ok {
		t.Fatalf("expected error entry for empty hooks list")
	}
}

func TestExecuteHookK8SBothTargets(t *testing.T) {
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	vc := &apiobjects.VC{Kubeconfig: []byte{}}
	cl := &apiobjects.Cluster{Uuid: "c-2"}
	k := makeK8sHook("kBoth", nil, "kind: List\nitems: []")
	if err := m.ExecuteHook(k, &fakeProvider{v: vc, c: cl}, pr); err == nil {
		t.Fatalf("expected error when deploying to both vc and cluster")
	}
}

// TestExecuteHookMyriAgentStoreClusterToAgentMapping verifies that StoreClusterToAgentMapping
// is called when executing a hook with name "deploy-myriagent" and a cluster is provided.
func TestExecuteHookMyriAgentStoreClusterToAgentMapping(t *testing.T) {
	initApiObjectsOnce()
	// Reset tracking so this test only inspects its own calls.
	testStorage.mu.Lock()
	testStorage.putCalls = testStorage.putCalls[:0]
	testStorage.mu.Unlock()

	// Set up minimal config so GetMyriAgentDeploymentYaml can succeed
	// We need MyriID to be set for the config to be valid
	if config.GetConfig() == nil {
		// Initialize config if not already initialized
		_ = config.PreProcess()
	}
	testConfig := config.GetConfig()
	if testConfig != nil {
		testConfig.MyriID = "test-myri-id-12345"
		caPath, caKeyPath := writeTestInternalCA(t)
		testConfig.Grpc.InternalCA = caPath
		testConfig.Grpc.InternalCAKey = caKeyPath
	}

	// Set up hook with name "deploy-myriagent" and cluster
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	hookName := "deploy-myriagent"
	clusterUUID := "test-cluster-uuid-67890"
	cl := &apiobjects.Cluster{Uuid: clusterUUID}
	hook := makeK8sHook("myriagent-hook", &hookName, "kind: Deployment\nmetadata:\n  name: myriagent")

	// Execute hook - it may fail during deployment, but StoreClusterToAgentMapping should be called
	_ = m.ExecuteHook(hook, &fakeProvider{c: cl}, pr)

	// Verify that StoreClusterToAgentMapping was called by checking Put calls
	// The key should contain the cluster UUID
	expectedKeyPrefix := tunables.GetClusterAgentMapBaseKey()
	found := false
	testStorage.mu.Lock()
	calls := append([]putCall(nil), testStorage.putCalls...)
	testStorage.mu.Unlock()
	for _, call := range calls {
		// Check if the key contains the cluster UUID and the base key
		if strings.Contains(call.key, clusterUUID) && strings.Contains(call.key, expectedKeyPrefix) {
			// Verify that the value (myriagent ID) is not empty
			if len(call.value) > 0 {
				found = true
				t.Logf("Found StoreClusterToAgentMapping call: key=%s, value=%s", call.key, string(call.value))
				break
			}
		}
	}

	if !found {
		t.Fatalf("StoreClusterToAgentMapping was not called. Put calls made: %d", len(calls))
	}
}

// TestGetHooksForVC_Filtering tests the core addon hook filtering logic
func TestGetHooksForVC_Filtering(t *testing.T) {
	m := Ctl()
	initApiObjectsOnce()

	m.cacheByFuncType = haxmap.New[string, *HookCache]()
	m.addonMetadata = make(map[string]*AddonMeta)

	global1 := makeK8sHook("global-1", nil, "global hook 1")
	global2 := makeK8sHook("global-2", nil, "global hook 2")
	err := m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, []*apiobjects.Hook{global1, global2})
	require.NoError(t, err)

	// Register addon hooks
	addonHook1 := makeK8sHook("addon-tsn-1", nil, "tsn hook 1")
	addonHook1.VcAddon = func(s string) *string { return &s }("tsn")

	addonHook2 := makeK8sHook("addon-tsn-2", nil, "tsn hook 2")
	addonHook2.VcAddon = func(s string) *string { return &s }("tsn")

	addonHook3 := makeK8sHook("addon-obs", nil, "observability hook")
	addonHook3.VcAddon = func(s string) *string { return &s }("observability")

	err = m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, []*apiobjects.Hook{addonHook1, addonHook2, addonHook3})
	require.NoError(t, err)

	testCases := []struct {
		testDescription string
		requestedAddons []string
		expectedCount   int
		expectedIDs     []string
		notExpectedIDs  []string
	}{
		{
			testDescription: "no addons requested returns only global hooks",
			requestedAddons: []string{},
			expectedCount:   2,
			expectedIDs:     []string{"global-1", "global-2"},
			notExpectedIDs:  []string{"addon-tsn-1", "addon-tsn-2", "addon-obs"},
		},
		{
			testDescription: "requested addon 'tsn' returns global + both tsn hooks",
			requestedAddons: []string{"tsn"},
			expectedCount:   4,
			expectedIDs:     []string{"global-1", "global-2", "addon-tsn-1", "addon-tsn-2"},
			notExpectedIDs:  []string{"addon-obs"},
		},
		{
			testDescription: "requested addon 'observability' returns global + 1 obs hook",
			requestedAddons: []string{"observability"},
			expectedCount:   3,
			expectedIDs:     []string{"global-1", "global-2", "addon-obs"},
			notExpectedIDs:  []string{"addon-tsn-1", "addon-tsn-2"},
		},
		{
			testDescription: "requested both addons returns global + all addon hooks",
			requestedAddons: []string{"tsn", "observability"},
			expectedCount:   5,
			expectedIDs:     []string{"global-1", "global-2", "addon-tsn-1", "addon-tsn-2", "addon-obs"},
			notExpectedIDs:  []string{},
		},
		{
			testDescription: "requested non-existent addon returns only global hooks",
			requestedAddons: []string{"nonexistent"},
			expectedCount:   2,
			expectedIDs:     []string{"global-1", "global-2"},
			notExpectedIDs:  []string{"addon-tsn-1", "addon-tsn-2", "addon-obs"},
		},
		{
			testDescription: "empty string in requested addons is ignored",
			requestedAddons: []string{""},
			expectedCount:   2,
			expectedIDs:     []string{"global-1", "global-2"},
			notExpectedIDs:  []string{"addon-tsn-1", "addon-tsn-2", "addon-obs"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.testDescription, func(t *testing.T) {
			hooks, err := m.GetHooksForVC(apiobjects.HookFunctionOnNewVc, tc.requestedAddons)
			require.NoError(t, err)
			require.Len(t, hooks, tc.expectedCount, "Expected %d hooks", tc.expectedCount)

			hookIDs := make(map[string]bool)
			for _, h := range hooks {
				hookIDs[h.Id] = true
			}

			for _, id := range tc.expectedIDs {
				assert.True(t, hookIDs[id], "Expected hook ID '%s' to be present", id)
			}
			for _, id := range tc.notExpectedIDs {
				assert.False(t, hookIDs[id], "Expected hook ID '%s' to be absent", id)
			}
		})
	}
}

// TestRegisterStaticHooks_AddonMetadata tests that addon metadata is built correctly
func TestRegisterStaticHooks_AddonMetadata(t *testing.T) {
	m := Ctl()
	initApiObjectsOnce()
	m.addonMetadata = make(map[string]*AddonMeta) // reset

	testCases := []struct {
		testDescription      string
		firstHooks           []*apiobjects.Hook
		secondHooks          []*apiobjects.Hook // optional second registration
		expectedAddonCount   int
		validateMetadataFunc func(t *testing.T, metadata map[string]*AddonMeta)
	}{
		{
			testDescription: "hook with VcAddon and ClusterLabelRequired registers metadata",
			firstHooks: []*apiobjects.Hook{
				{
					Id:                   "tsn-hook",
					Ftype:                apiobjects.HookFunctionOnNewVc,
					VcAddon:              func(s string) *string { return &s }("tsn"),
					ClusterLabelRequired: func(s string) *string { return &s }("myriplane/capability-tsn"),
				},
			},
			expectedAddonCount: 1,
			validateMetadataFunc: func(t *testing.T, metadata map[string]*AddonMeta) {
				require.Contains(t, metadata, "tsn")
				assert.Equal(t, "myriplane/capability-tsn", metadata["tsn"].ClusterLabelRequired)
			},
		},
		{
			testDescription: "hook with VcAddon but no ClusterLabelRequired registers empty metadata",
			firstHooks: []*apiobjects.Hook{
				{
					Id:      "obs-hook",
					Ftype:   apiobjects.HookFunctionOnNewVc,
					VcAddon: func(s string) *string { return &s }("observability"),
				},
			},
			expectedAddonCount: 1,
			validateMetadataFunc: func(t *testing.T, metadata map[string]*AddonMeta) {
				require.Contains(t, metadata, "observability")
				assert.Empty(t, metadata["observability"].ClusterLabelRequired)
			},
		},
		{
			testDescription: "global hooks (no VcAddon) do not add to metadata",
			firstHooks: []*apiobjects.Hook{
				{
					Id:    "global-hook",
					Ftype: apiobjects.HookFunctionOnNewVc,
				},
			},
			expectedAddonCount: 0,
			validateMetadataFunc: func(t *testing.T, metadata map[string]*AddonMeta) {
				assert.Empty(t, metadata)
			},
		},
		{
			testDescription: "multiple addon hooks populate metadata for all addons",
			firstHooks: []*apiobjects.Hook{
				{
					Id:                   "tsn-hook-1",
					Ftype:                apiobjects.HookFunctionOnNewVc,
					VcAddon:              func(s string) *string { return &s }("tsn"),
					ClusterLabelRequired: func(s string) *string { return &s }("label-tsn"),
				},
				{
					Id:                   "gpu-hook",
					Ftype:                apiobjects.HookFunctionOnNewVc,
					VcAddon:              func(s string) *string { return &s }("gpu"),
					ClusterLabelRequired: func(s string) *string { return &s }("label-gpu"),
				},
				{
					Id:      "obs-hook",
					Ftype:   apiobjects.HookFunctionOnNewVc,
					VcAddon: func(s string) *string { return &s }("observability"),
				},
			},
			expectedAddonCount: 3,
			validateMetadataFunc: func(t *testing.T, metadata map[string]*AddonMeta) {
				assert.Contains(t, metadata, "tsn")
				assert.Equal(t, "label-tsn", metadata["tsn"].ClusterLabelRequired)
				assert.Contains(t, metadata, "gpu")
				assert.Equal(t, "label-gpu", metadata["gpu"].ClusterLabelRequired)
				assert.Contains(t, metadata, "observability")
				assert.Empty(t, metadata["observability"].ClusterLabelRequired)
			},
		},
		{
			testDescription: "registering another hook with same addon does not overwrite metadata",
			firstHooks: []*apiobjects.Hook{
				{
					Id:                   "tsn-hook-first",
					Ftype:                apiobjects.HookFunctionOnNewVc,
					VcAddon:              func(s string) *string { return &s }("tsn"),
					ClusterLabelRequired: func(s string) *string { return &s }("label-tsn"),
				},
			},
			secondHooks: []*apiobjects.Hook{
				{
					Id:                   "tsn-hook-second",
					Ftype:                apiobjects.HookFunctionOnNewVc,
					VcAddon:              func(s string) *string { return &s }("tsn"),
					ClusterLabelRequired: func(s string) *string { return &s }("different-label"),
				},
			},
			expectedAddonCount: 1,
			validateMetadataFunc: func(t *testing.T, metadata map[string]*AddonMeta) {
				require.Contains(t, metadata, "tsn")
				// Should keep original label, not overwrite with "different-label"
				assert.Equal(t, "label-tsn", metadata["tsn"].ClusterLabelRequired)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.testDescription, func(t *testing.T) {
			// Reset both cache and metadata for isolated test
			m.cacheByFuncType = haxmap.New[string, *HookCache]()
			m.addonMetadata = make(map[string]*AddonMeta)

			err := m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, tc.firstHooks)
			require.NoError(t, err)

			if tc.secondHooks != nil {
				err = m.RegisterStaticHooks(apiobjects.HookFunctionOnNewVc, tc.secondHooks)
				require.NoError(t, err)
			}

			require.Len(t, m.addonMetadata, tc.expectedAddonCount)
			tc.validateMetadataFunc(t, m.addonMetadata)
		})
	}
}

// TestGetLoadedAddons returns all registered addon names
func TestGetLoadedAddons(t *testing.T) {
	m := Ctl()
	m.addonMetadata = make(map[string]*AddonMeta)

	testCases := []struct {
		testDescription string
		setupFunc       func()
		expectedAddons  map[string]bool
	}{
		{
			testDescription: "empty metadata returns empty map",
			setupFunc:       func() {},
			expectedAddons:  map[string]bool{},
		},
		{
			testDescription: "returns all registered addon names",
			setupFunc: func() {
				m.addonMetadata["tsn"] = &AddonMeta{ClusterLabelRequired: "myriplane/capability-tsn"}
				m.addonMetadata["observability"] = &AddonMeta{}
				m.addonMetadata["gpu"] = &AddonMeta{ClusterLabelRequired: "myriplane/capability-gpu"}
			},
			expectedAddons: map[string]bool{
				"tsn":           true,
				"observability": true,
				"gpu":           true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.testDescription, func(t *testing.T) {
			m.addonMetadata = make(map[string]*AddonMeta) // reset
			tc.setupFunc()

			addons := m.GetLoadedAddons()
			assert.Len(t, addons, len(tc.expectedAddons))
			for name := range tc.expectedAddons {
				assert.True(t, addons[name], "Expected addon '%s' to be loaded", name)
			}
		})
	}
}

// TestGetClusterLabelForAddon tests O(1) lookup
func TestGetClusterLabelForAddon(t *testing.T) {
	m := Ctl()
	m.addonMetadata = make(map[string]*AddonMeta)

	testCases := []struct {
		testDescription string
		setupFunc       func()
		addonName       string
		expectedLabel   string
	}{
		{
			testDescription: "empty map returns empty string for any addon",
			setupFunc:       func() {},
			addonName:       "any-addon",
			expectedLabel:   "",
		},
		{
			testDescription: "returns correct label for known addon",
			setupFunc: func() {
				m.addonMetadata["tsn"] = &AddonMeta{ClusterLabelRequired: "myriplane/capability-tsn"}
			},
			addonName:     "tsn",
			expectedLabel: "myriplane/capability-tsn",
		},
		{
			testDescription: "returns empty string for addon with no label requirement",
			setupFunc: func() {
				m.addonMetadata["no-label"] = &AddonMeta{}
			},
			addonName:     "no-label",
			expectedLabel: "",
		},
		{
			testDescription: "returns empty string for unknown addon",
			setupFunc: func() {
				m.addonMetadata["known-addon"] = &AddonMeta{}
			},
			addonName:     "unknown-addon",
			expectedLabel: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.testDescription, func(t *testing.T) {
			m.addonMetadata = make(map[string]*AddonMeta) // reset
			tc.setupFunc()

			label := m.GetClusterLabelForAddon(tc.addonName)
			assert.Equal(t, tc.expectedLabel, label)
		})
	}
}

func TestGetTransparentMetaPrefixesForAddons(t *testing.T) {
	m := Ctl()
	m.addonMetadata = make(map[string]*AddonMeta)
	m.globalTransparentPrefixes = nil

	m.RegisterTransparentMetaPrefixes(
		map[string][]string{
			"tsn":           []string{"k8s.v1.cni.cncf.io", "app.test"},
			"observability": []string{"obs.meta"},
		},
		[]string{"global.prefix", "app.test"},
	)

	t.Run("empty addons returns global prefixes", func(t *testing.T) {
		got := m.GetTransparentMetaPrefixesForAddons(nil)
		assert.Equal(t, []string{"app.test", "global.prefix"}, got)
	})

	t.Run("single addon returns union with global", func(t *testing.T) {
		got := m.GetTransparentMetaPrefixesForAddons([]string{"tsn"})
		assert.Equal(t, []string{"app.test", "global.prefix", "k8s.v1.cni.cncf.io"}, got)
	})

	t.Run("multiple addons returns sorted deduped union", func(t *testing.T) {
		got := m.GetTransparentMetaPrefixesForAddons([]string{"tsn", "observability"})
		assert.Equal(t, []string{"app.test", "global.prefix", "k8s.v1.cni.cncf.io", "obs.meta"}, got)
	})
}

func TestSubstituteHookVars_NoPlaceholders(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	doc := "kind: ConfigMap\nmetadata:\n  name: plain"
	out, err := substituteHookVars(doc, &fakeProvider{}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != doc {
		t.Fatalf("expected document unchanged, got %q", out)
	}
}

func TestSubstituteHookVars_PullSecretWithCluster(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	cl := &apiobjects.Cluster{Uuid: "test-cluster-1"}
	doc := "secret: {{MYRIREG_CLUSTER_PULL_SECRET}}"

	out, err := substituteHookVars(doc, &fakeProvider{c: cl, regCreds: "dGVzdC1jcmVkcw=="}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "dGVzdC1jcmVkcw==") {
		t.Fatalf("expected pull secret value in output, got %q", out)
	}
	if strings.Contains(out, "{{MYRIREG_CLUSTER_PULL_SECRET}}") {
		t.Fatalf("placeholder was not substituted")
	}
}

func TestSubstituteHookVars_PullSecretNoCluster(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	doc := "secret: {{MYRIREG_CLUSTER_PULL_SECRET}}"

	// Without a cluster, the pull secret placeholder should not be resolved
	// and mustache will replace it with empty string (AllowMissingVariables=true)
	out, err := substituteHookVars(doc, &fakeProvider{regCreds: "should-not-appear"}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "should-not-appear") {
		t.Fatalf("pull secret should not be substituted without a cluster")
	}
}

func TestSubstituteHookVars_PullSecretError(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	cl := &apiobjects.Cluster{Uuid: "test-cluster-err"}
	doc := "secret: {{MYRIREG_CLUSTER_PULL_SECRET}}"

	// When GetRegistryCredentials fails, empty string should be used
	out, err := substituteHookVars(doc, &fakeProvider{c: cl, shouldFail: true}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "{{MYRIREG_CLUSTER_PULL_SECRET}}") {
		t.Fatalf("placeholder was not substituted even on error")
	}
}

func TestSubstituteHookVars_RegistryVarsPresent(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	doc := "ip: {{REG_IP}}\nname: {{REG_NAME}}\ncert: {{CA_CERT_B64}}"

	out, err := substituteHookVars(doc, &fakeProvider{}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Placeholders should be replaced (even if values are empty from config)
	if strings.Contains(out, "{{REG_IP}}") || strings.Contains(out, "{{REG_NAME}}") || strings.Contains(out, "{{CA_CERT_B64}}") {
		t.Fatalf("registry variable placeholders were not substituted, got %q", out)
	}
}

func TestSubstituteHookVars_CACertIsBase64Encoded(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	doc := "cert: {{CA_CERT_B64}}"

	out, err := substituteHookVars(doc, &fakeProvider{}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Extract the value after "cert: "
	val := strings.TrimPrefix(out, "cert: ")
	// Even if empty PEM, it should be valid base64
	if _, decErr := base64.StdEncoding.DecodeString(val); decErr != nil {
		t.Fatalf("CA_CERT_B64 value is not valid base64: %q, err: %v", val, decErr)
	}
}

func TestSubstituteHookVars_AllPlaceholdersSinglePass(t *testing.T) {
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	cl := &apiobjects.Cluster{Uuid: "cluster-singlepass"}
	doc := "pull: {{MYRIREG_CLUSTER_PULL_SECRET}}\nip: {{REG_IP}}\nname: {{REG_NAME}}\ncert: {{CA_CERT_B64}}"

	out, err := substituteHookVars(doc, &fakeProvider{c: cl, regCreds: "my-pull-secret"}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// All placeholders must be gone
	if strings.Contains(out, "{{") {
		t.Fatalf("some placeholders were not substituted: %q", out)
	}
	// Pull secret value should be present
	if !strings.Contains(out, "my-pull-secret") {
		t.Fatalf("expected pull secret in output, got %q", out)
	}
}

func setupTunablesForHookTest(t *testing.T, tunablesYAML string) {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(tunablesYAML), &root); err != nil {
		t.Fatalf("failed to unmarshal tunables yaml: %v", err)
	}
	if len(root.Content) == 0 {
		t.Fatalf("expected yaml document content")
	}
	if err := tunables.SetupTunables(*root.Content[0]); err != nil {
		t.Fatalf("failed to setup tunables: %v", err)
	}
}

func TestSubstituteHookVars_PullSecretFallbackToTunables(t *testing.T) {
	setupTunablesForHookTest(t, `
myriagent_image_registry: myrireg.local
myriagent_registry_username: fallback-user
myriagent_registry_password: fallback-pass
`)

	expected := tunables.GetMyriAgentDockerConfigJSON()
	if expected == "" {
		t.Fatalf("expected non-empty docker config from tunables fallback")
	}
	if _, err := base64.StdEncoding.DecodeString(expected); err != nil {
		t.Fatalf("expected valid base64 docker config, got err: %v", err)
	}

	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())
	cl := &apiobjects.Cluster{Uuid: "cluster-fallback"}
	doc := "secret: {{MYRIREG_CLUSTER_PULL_SECRET}}"

	out, err := substituteHookVars(doc, &fakeProvider{c: cl, regCreds: ""}, pr)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, expected) {
		t.Fatalf("expected tunables fallback secret in output, got %q", out)
	}
}

func TestExecuteHookList(t *testing.T) {
	m := Ctl()
	pr := apiobjects.NewTranscriptPrinterTee(apiobjects.NewTranscript())

	t.Run("empty hook list returns empty maps cleanly", func(t *testing.T) {
		transcripts, errs := m.ExecuteHookList(nil, &fakeProvider{}, map[string]struct{}{}, nil)
		assert.Empty(t, transcripts, "expected no transcripts for empty hook list")
		assert.Empty(t, errs, "expected no errors for empty hook list")
	})

	t.Run("empty hook list with printer does not panic", func(t *testing.T) {
		transcripts, errs := m.ExecuteHookList([]*apiobjects.Hook{}, &fakeProvider{}, map[string]struct{}{}, pr)
		assert.Empty(t, transcripts)
		assert.Empty(t, errs)
	})

	t.Run("ignored hook IDs are skipped — no transcript or error entry", func(t *testing.T) {
		hook := makeK8sHook("skipped-hook", nil, "kind: List\nitems: []")
		ignoreList := map[string]struct{}{"skipped-hook": {}}

		transcripts, errs := m.ExecuteHookList([]*apiobjects.Hook{hook}, &fakeProvider{}, ignoreList, nil)
		assert.Empty(t, transcripts, "skipped hook must not appear in transcripts")
		assert.Empty(t, errs, "skipped hook must not appear in errors")
	})

	t.Run("executed hook that fails records error under hook ID", func(t *testing.T) {
		// A K8S hook with no VC or cluster will always error: "no VC or Cluster from hook provider"
		hook := makeK8sHook("failing-hook", nil, "kind: List\nitems: []")

		transcripts, errs := m.ExecuteHookList([]*apiobjects.Hook{hook}, &fakeProvider{}, map[string]struct{}{}, pr)
		assert.Contains(t, transcripts, "failing-hook", "expected transcript entry for the executed hook")
		assert.Contains(t, errs, "failing-hook", "expected error entry under the hook's ID")
	})

	t.Run("executed hook that succeeds is absent from error map", func(t *testing.T) {
		hook := makeK8sHook("ok-hook", nil, "kind: List\nitems: []")
		ignoreList := map[string]struct{}{"ok-hook": {}}

		_, errs := m.ExecuteHookList([]*apiobjects.Hook{hook}, &fakeProvider{}, ignoreList, nil)
		assert.NotContains(t, errs, "ok-hook", "ignored hook must not appear in error map")
	})
}
