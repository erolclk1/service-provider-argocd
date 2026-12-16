package controller

import (
	"context"
	"strings"
	"testing"

	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	fluxmeta "github.com/fluxcd/pkg/apis/meta"
	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/openmcp-project/controller-utils/pkg/clusters"
	"github.com/openmcp-project/opencontrolplane-runtime/pkg/serviceprovider"
	clusteraccess "github.com/openmcp-project/opencontrolplane-runtime/pkg/serviceprovider/clusteraccess"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

const (
	testTenantNamespace = "tenant-ns"
	testCRNamespace     = "default"
	testCRName          = "my-argocd"
)

// End-of-life dates that are always in the future or the past.
const (
	eolFuture = "31.12.2999"
	eolPast   = "01.01.2000"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		clientgoscheme.AddToScheme, apiv1alpha1.AddToScheme, helmv2.AddToScheme, sourcev1.AddToScheme,
	} {
		if err := add(s); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// testVersion builds a version entry; endOfLife "" means no end-of-life date.
func testVersion(version, chart, endOfLife string) apiv1alpha1.ArgoCDVersion {
	url := "oci://example.com/argo-cd"
	return apiv1alpha1.ArgoCDVersion{Version: version, ChartVersion: chart, ChartURL: &url, EndOfLife: endOfLife}
}

func testCond(typ string, status metav1.ConditionStatus, reason, msg string) metav1.Condition {
	return metav1.Condition{Type: typ, Status: status, Reason: reason, Message: msg, LastTransitionTime: metav1.Now()}
}

// testEnv runs CreateOrUpdate against fake onboarding, platform and MCP
// clients. The HelmRelease starts with the given conditions, standing in for
// what Flux would report.
type testEnv struct {
	t          *testing.T
	onboarding client.Client
	platform   client.Client
	reconciler *ArgoCDReconciler
	clusterCtx clusteraccess.ClusterContext
}

func newTestEnv(t *testing.T, cr *apiv1alpha1.ArgoCD, hrConditions ...metav1.Condition) *testEnv {
	t.Helper()
	s := testScheme(t)
	onboarding := fake.NewClientBuilder().WithScheme(s).
		WithObjects(cr).WithStatusSubresource(&apiv1alpha1.ArgoCD{}).Build()
	hr := &helmv2.HelmRelease{
		ObjectMeta: metav1.ObjectMeta{Name: "argocd", Namespace: testTenantNamespace},
		Status:     helmv2.HelmReleaseStatus{Conditions: hrConditions},
	}
	platform := fake.NewClientBuilder().WithScheme(s).WithObjects(hr).Build()
	mcp := fake.NewClientBuilder().WithScheme(s).Build()

	return &testEnv{
		t:          t,
		onboarding: onboarding,
		platform:   platform,
		reconciler: &ArgoCDReconciler{
			OnboardingCluster: clusters.NewTestClusterFromClient("onboarding", onboarding),
			PlatformCluster:   clusters.NewTestClusterFromClient("platform", platform),
			PodNamespace:      "sp-argocd",
		},
		clusterCtx: clusteraccess.ClusterContext{
			MCPCluster:         clusters.NewTestClusterFromClient("mcp", mcp),
			MCPAccessSecretKey: client.ObjectKey{Namespace: testTenantNamespace, Name: "mcp-kubeconfig"},
		},
	}
}

// reconcile fetches the CR fresh and runs CreateOrUpdate on it. It returns the
// in-memory object, whose status the framework would write afterwards.
func (e *testEnv) reconcile(pc *apiv1alpha1.ProviderConfig) (*apiv1alpha1.ArgoCD, error) {
	e.t.Helper()
	obj := e.getCR()
	_, err := e.reconciler.CreateOrUpdate(context.Background(), obj, pc, e.clusterCtx)
	return obj, err
}

func (e *testEnv) getCR() *apiv1alpha1.ArgoCD {
	e.t.Helper()
	obj := &apiv1alpha1.ArgoCD{}
	if err := e.onboarding.Get(context.Background(), client.ObjectKey{Namespace: testCRNamespace, Name: testCRName}, obj); err != nil {
		e.t.Fatalf("getting ArgoCD CR: %v", err)
	}
	return obj
}

func (e *testEnv) ociTag() string {
	e.t.Helper()
	repo := &sourcev1.OCIRepository{}
	if err := e.platform.Get(context.Background(), client.ObjectKey{Namespace: testTenantNamespace, Name: "argocd"}, repo); err != nil {
		e.t.Fatalf("getting OCIRepository: %v", err)
	}
	return repo.Spec.Reference.Tag
}

func (e *testEnv) helmValues() string {
	e.t.Helper()
	hr := &helmv2.HelmRelease{}
	if err := e.platform.Get(context.Background(), client.ObjectKey{Namespace: testTenantNamespace, Name: "argocd"}, hr); err != nil {
		e.t.Fatalf("getting HelmRelease: %v", err)
	}
	if hr.Spec.Values == nil {
		return ""
	}
	return string(hr.Spec.Values.Raw)
}

func newCR(version string) *apiv1alpha1.ArgoCD {
	return &apiv1alpha1.ArgoCD{
		ObjectMeta: metav1.ObjectMeta{Name: testCRName, Namespace: testCRNamespace},
		Spec:       apiv1alpha1.ArgoCDSpec{Version: version},
	}
}

func readyCond(obj *apiv1alpha1.ArgoCD) *metav1.Condition {
	return meta.FindStatusCondition(*obj.GetConditions(), serviceprovider.ServiceProviderConditionReady)
}

func pcWith(versions ...apiv1alpha1.ArgoCDVersion) *apiv1alpha1.ProviderConfig {
	return &apiv1alpha1.ProviderConfig{Spec: apiv1alpha1.ProviderConfigSpec{Versions: versions}}
}

var hrReady = testCond(fluxmeta.ReadyCondition, metav1.ConditionTrue, "UpgradeSucceeded", "ok")

func TestCreateOrUpdate_PatchRollRewritesSpec(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.4"), hrReady)
	pc := pcWith(testVersion("v3.5.4", "10.4.0", ""), testVersion("v3.5.6", "10.4.2", ""))

	obj, err := env.reconcile(pc)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.getCR().Spec.Version; got != "v3.5.6" {
		t.Errorf("spec.version = %q, want v3.5.6", got)
	}
	if got := env.ociTag(); got != "10.4.2" {
		t.Errorf("chart tag = %q, want 10.4.2", got)
	}
	repo := &sourcev1.OCIRepository{}
	if err := env.platform.Get(context.Background(), client.ObjectKey{Namespace: testTenantNamespace, Name: "argocd"}, repo); err != nil {
		t.Fatal(err)
	}
	// Some charts (e.g. argo-cd 10.12.1) put the provenance layer first.
	if repo.Spec.LayerSelector == nil || repo.Spec.LayerSelector.MediaType != "application/vnd.cncf.helm.chart.content.v1.tar+gzip" {
		t.Errorf("layerSelector = %+v, want the Helm chart content layer", repo.Spec.LayerSelector)
	}
	if c := readyCond(obj); c == nil || c.Status != metav1.ConditionTrue {
		t.Errorf("Ready condition = %+v, want Ready=True", c)
	}
	if strings.Contains(env.helmValues(), "ui.bannercontent") {
		t.Error("no banner expected for a supported version")
	}
}

func TestCreateOrUpdate_EndOfLifeShowsBanner(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.6"), hrReady)
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolFuture), testVersion("v3.6.2", "11.0.1", ""))

	obj, err := env.reconcile(pc)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.getCR().Spec.Version; got != "v3.5.6" {
		t.Errorf("spec.version = %q, want unchanged v3.5.6 before the end-of-life date", got)
	}
	if values := env.helmValues(); !strings.Contains(values, "ui.bannercontent") || !strings.Contains(values, eolFuture) {
		t.Errorf("banner with the date expected in Helm values, got %s", values)
	}
	if c := readyCond(obj); c == nil || c.Status != metav1.ConditionTrue {
		t.Errorf("Ready condition = %+v, want Ready=True", c)
	}
}

func TestCreateOrUpdate_EndOfLifePassedForcesUpgrade(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.6"), hrReady)
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolPast), testVersion("v3.6.0", "11.0.0", ""), testVersion("v3.6.2", "11.0.1", ""))

	if _, err := env.reconcile(pc); err != nil {
		t.Fatal(err)
	}
	if got := env.getCR().Spec.Version; got != "v3.6.2" {
		t.Errorf("spec.version = %q, want v3.6.2", got)
	}
	if got := env.ociTag(); got != "11.0.1" {
		t.Errorf("chart tag = %q, want 11.0.1", got)
	}
	if strings.Contains(env.helmValues(), "ui.bannercontent") {
		t.Error("no banner expected once the successor is installed")
	}
}

func TestCreateOrUpdate_BlockedKeepsVersion(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.6"), hrReady)
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolPast))

	obj, err := env.reconcile(pc)
	if err != nil {
		t.Fatal(err)
	}
	if got := env.getCR().Spec.Version; got != "v3.5.6" {
		t.Errorf("spec.version = %q, want unchanged v3.5.6", got)
	}
	if c := readyCond(obj); c == nil || c.Status != metav1.ConditionTrue {
		t.Errorf("Ready condition = %+v, want Ready=True", c)
	}
	if !strings.Contains(env.helmValues(), "ui.bannercontent") {
		t.Error("banner must stay while blocked")
	}
}

func TestCreateOrUpdate_ConcurrentTenantEditIsNotOverwritten(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.4"), hrReady)
	pc := pcWith(testVersion("v3.5.4", "10.4.0", ""), testVersion("v3.5.6", "10.4.2", ""), testVersion("v3.6.2", "11.0.1", ""))

	stale := env.getCR()
	// The tenant moves to v3.6.2 after the controller read the object.
	fresh := env.getCR()
	fresh.Spec.Version = "v3.6.2"
	if err := env.onboarding.Update(context.Background(), fresh); err != nil {
		t.Fatal(err)
	}

	_, err := env.reconciler.CreateOrUpdate(context.Background(), stale, pc, env.clusterCtx)
	if !apierrors.IsConflict(err) {
		t.Fatalf("expected a conflict error, got %v", err)
	}
	if got := env.getCR().Spec.Version; got != "v3.6.2" {
		t.Errorf("spec.version = %q, want tenant's v3.6.2", got)
	}
}

func TestCreateOrUpdate_FailedUpgradeKeepsCR(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.6"),
		testCond(fluxmeta.ReadyCondition, metav1.ConditionFalse, helmv2.UpgradeFailedReason, "pods not ready"),
		testCond(fluxmeta.StalledCondition, metav1.ConditionTrue, "RetriesExceeded", "retries exhausted"),
	)
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolPast), testVersion("v3.6.2", "11.0.1", ""))

	obj, err := env.reconcile(pc)
	if err != nil {
		t.Fatalf("a failed release must not return an error (no hot loop), got %v", err)
	}
	if c := readyCond(obj); c == nil || c.Status != metav1.ConditionFalse || c.Reason != "UpgradeFailed" {
		t.Errorf("Ready condition = %+v, want Ready=False/UpgradeFailed", c)
	}
	cr := env.getCR()
	if !cr.DeletionTimestamp.IsZero() {
		t.Error("CR must not be deleted")
	}
	if cr.Spec.Version != "v3.6.2" {
		t.Errorf("spec.version = %q, want target v3.6.2 kept", cr.Spec.Version)
	}
}

func TestCreateOrUpdate_StaleReadyConditionIsNotReady(t *testing.T) {
	// Flux has not looked at the new spec yet: Ready=True belongs to generation 1.
	stale := hrReady
	stale.ObservedGeneration = 1
	env := newTestEnv(t, newCR("v3.5.6"), stale)
	hr := &helmv2.HelmRelease{}
	key := client.ObjectKey{Namespace: testTenantNamespace, Name: "argocd"}
	if err := env.platform.Get(context.Background(), key, hr); err != nil {
		t.Fatal(err)
	}
	hr.Generation = 2
	if err := env.platform.Update(context.Background(), hr); err != nil {
		t.Fatal(err)
	}

	obj, err := env.reconcile(pcWith(testVersion("v3.5.6", "10.4.2", "")))
	if err != nil {
		t.Fatal(err)
	}
	if c := readyCond(obj); c == nil || c.Status == metav1.ConditionTrue {
		t.Errorf("Ready condition = %+v, want not Ready until Flux observed the new spec", c)
	}
}

func TestCreateOrUpdate_InvalidProviderConfig(t *testing.T) {
	env := newTestEnv(t, newCR("v3.5.4"), hrReady)
	pc := pcWith(testVersion("v3.5.4", "10.4.0", "31.02.2027"), testVersion("v3.5.6", "10.4.2", ""))

	obj, err := env.reconcile(pc)
	if err != nil {
		t.Fatal(err)
	}
	if c := readyCond(obj); c == nil || c.Reason != reasonInvalidProviderConfig {
		t.Errorf("Ready condition = %+v, want InvalidProviderConfig", c)
	}
	if got := env.getCR().Spec.Version; got != "v3.5.4" {
		t.Errorf("spec.version = %q, want unchanged", got)
	}
}

// newTestEnvNotInstalled is newTestEnv for a brand-new instance: no
// HelmRelease exists yet.
func newTestEnvNotInstalled(t *testing.T, cr *apiv1alpha1.ArgoCD) *testEnv {
	t.Helper()
	env := newTestEnv(t, cr)
	hr := &helmv2.HelmRelease{ObjectMeta: metav1.ObjectMeta{Name: "argocd", Namespace: testTenantNamespace}}
	if err := env.platform.Delete(context.Background(), hr); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestCreateOrUpdate_NewInstanceAfterEndOfLifeStartsOnSuccessor(t *testing.T) {
	env := newTestEnvNotInstalled(t, newCR("v3.5.6"))
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolPast), testVersion("v3.6.2", "11.0.1", ""))

	if _, err := env.reconcile(pc); err != nil {
		t.Fatal(err)
	}
	if got := env.getCR().Spec.Version; got != "v3.6.2" {
		t.Errorf("spec.version = %q, want v3.6.2", got)
	}
	if got := env.ociTag(); got != "11.0.1" {
		t.Errorf("chart tag = %q, want 11.0.1", got)
	}
}

func TestCreateOrUpdate_NewInstanceBeforeEndOfLifeIsAllowed(t *testing.T) {
	env := newTestEnvNotInstalled(t, newCR("v3.5.6"))
	pc := pcWith(testVersion("v3.5.6", "10.4.2", eolFuture), testVersion("v3.6.2", "11.0.1", ""))

	if _, err := env.reconcile(pc); err != nil {
		t.Fatal(err)
	}
	if got := env.ociTag(); got != "10.4.2" {
		t.Errorf("chart tag = %q, want 10.4.2 (installed on its own version)", got)
	}
}
