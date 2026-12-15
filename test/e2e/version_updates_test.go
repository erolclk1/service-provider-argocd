package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	sourcev1 "github.com/fluxcd/source-controller/api/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/klient/wait/conditions"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
	"sigs.k8s.io/e2e-framework/pkg/features"

	"github.com/openmcp-project/openmcp-testing/pkg/clusterutils"
	"github.com/openmcp-project/openmcp-testing/pkg/providers"

	apiv1alpha1 "github.com/openmcp-project/service-provider-argocd/api/v1alpha1"
)

// Fixtures for TestVersionUpdates. Each version is a real Argo CD image tag;
// each chart is a published argo-helm chart whose appVersion matches it
// (except v3.5.4, which reuses the suite's existing fixture). The image tag
// is set explicitly via global.image.tag, as in the other tests.
const (
	versionUpdatesName = "test-version-updates"

	vuV354, vuChart354 = "v3.5.4", "10.4.0"
	vuV355, vuChart355 = "v3.5.5", "10.11.0"
	vuV361, vuChart361 = "v3.6.1", "10.12.1"
	vuV362, vuChart362 = "v3.6.2", "10.18.4"
)

// vuVersion builds a ProviderConfig version entry that runs the given image
// tag. endOfLife "" means no end-of-life date. extra is set next to global
// (used to inject a broken value).
func vuVersion(t *testing.T, version, chart, endOfLife string, extra map[string]any) apiv1alpha1.ArgoCDVersion {
	t.Helper()
	values := map[string]any{
		"global": map[string]any{"image": map[string]any{"repository": imagesRepo, "tag": version}},
	}
	for k, v := range extra {
		values[k] = v
	}
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatalf("marshal values: %v", err)
	}
	return apiv1alpha1.ArgoCDVersion{
		Version:      version,
		ChartVersion: chart,
		ChartURL:     ptr.To(testArgoCDChartURL),
		Values:       &apiextensionsv1.JSON{Raw: raw},
		EndOfLife:    endOfLife,
	}
}

// vuFuture and vuPast return end-of-life dates (dd.mm.yyyy) that lie safely
// in the future or the past for the whole test run.
func vuFuture() string { return time.Now().UTC().AddDate(0, 2, 0).Format(apiv1alpha1.EndOfLifeLayout) }
func vuPast() string   { return time.Now().UTC().AddDate(0, 0, -2).Format(apiv1alpha1.EndOfLifeLayout) }

// setProviderConfigVersions creates or updates the ProviderConfig with the
// given versions and a short poll interval.
func setProviderConfigVersions(ctx context.Context, t *testing.T, c *envconf.Config, versions ...apiv1alpha1.ArgoCDVersion) {
	t.Helper()
	cl := c.Client().Resources().GetControllerRuntimeClient()
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		pc := &apiv1alpha1.ProviderConfig{}
		err := cl.Get(ctx, client.ObjectKey{Name: "argocd"}, pc)
		if apierrors.IsNotFound(err) {
			pc = &apiv1alpha1.ProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: "argocd"}}
			pc.Spec.Versions = versions
			pc.Spec.PollInterval = &metav1.Duration{Duration: 10 * time.Second}
			return cl.Create(ctx, pc)
		}
		if err != nil {
			return err
		}
		pc.Spec.Versions = versions
		pc.Spec.PollInterval = &metav1.Duration{Duration: 10 * time.Second}
		return cl.Update(ctx, pc)
	})
	if err != nil {
		t.Fatalf("setting ProviderConfig versions: %v", err)
	}
}

// vuClients bundles the clients a TestVersionUpdates step needs.
type vuClients struct {
	onboarding client.Client
	mcp        client.Client
	platform   client.Client
}

func newVUClients(ctx context.Context, t *testing.T, c *envconf.Config) vuClients {
	t.Helper()
	onboarding, err := clusterutils.OnboardingConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := apiv1alpha1.AddToScheme(onboarding.Client().Resources().GetScheme()); err != nil {
		t.Fatal(err)
	}
	mcp, err := clusterutils.MCPConfig(ctx, c, versionUpdatesName)
	if err != nil {
		t.Fatal(err)
	}
	return vuClients{
		onboarding: onboarding.Client().Resources().GetControllerRuntimeClient(),
		mcp:        mcp.Client().Resources().GetControllerRuntimeClient(),
		platform:   c.Client().Resources().GetControllerRuntimeClient(),
	}
}

func (v vuClients) cr(ctx context.Context) (*apiv1alpha1.ArgoCD, error) {
	obj := &apiv1alpha1.ArgoCD{}
	err := v.onboarding.Get(ctx, client.ObjectKey{Name: versionUpdatesName, Namespace: "default"}, obj)
	return obj, err
}

func readyCondition(obj *apiv1alpha1.ArgoCD) *metav1.Condition {
	return meta.FindStatusCondition(obj.Status.Conditions, "Ready")
}

// serverImage returns the image of the argocd-server Deployment on the MCP
// once its rollout is complete, or "" while it is still rolling out.
func (v vuClients) serverImage(ctx context.Context) string {
	list := &appsv1.DeploymentList{}
	if err := v.mcp.List(ctx, list, client.InNamespace("argocd"),
		client.MatchingLabels{"app.kubernetes.io/component": "server", "app.kubernetes.io/part-of": "argocd"}); err != nil || len(list.Items) == 0 {
		return ""
	}
	d := list.Items[0]
	if d.Status.ObservedGeneration < d.Generation || d.Status.UpdatedReplicas != d.Status.Replicas || d.Status.UnavailableReplicas > 0 {
		return ""
	}
	return d.Spec.Template.Spec.Containers[0].Image
}

func (v vuClients) argocdCM(ctx context.Context) map[string]string {
	cm := &corev1.ConfigMap{}
	if err := v.mcp.Get(ctx, client.ObjectKey{Name: "argocd-cm", Namespace: "argocd"}, cm); err != nil {
		return nil
	}
	return cm.Data
}

// eventually polls check until it returns "" (success) or the timeout ends.
// check returns a description of what is still wrong.
func eventually(ctx context.Context, t *testing.T, timeout time.Duration, what string, check func(ctx context.Context) string) {
	t.Helper()
	last := ""
	err := wait.For(func(ctx context.Context) (bool, error) {
		last = check(ctx)
		return last == "", nil
	}, wait.WithTimeout(timeout), wait.WithInterval(5*time.Second), wait.WithContext(ctx))
	if err != nil {
		t.Fatalf("%s: %v (last state: %s)", what, err, last)
	}
}

// stays fails as soon as check reports a problem (non-empty string) at any
// time during the given period.
func stays(ctx context.Context, t *testing.T, period time.Duration, what string, check func(ctx context.Context) string) {
	t.Helper()
	deadline := time.Now().Add(period)
	for time.Now().Before(deadline) {
		if msg := check(ctx); msg != "" {
			t.Fatalf("%s: %s", what, msg)
		}
		time.Sleep(5 * time.Second)
	}
}

// specIs checks spec.version, Ready=True with the given reason ("" = any
// reason except the deprecation ones) and the running server image.
func (v vuClients) specIs(version, reason string) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		obj, err := v.cr(ctx)
		if err != nil {
			return err.Error()
		}
		if obj.Spec.Version != version {
			return fmt.Sprintf("spec.version=%s", obj.Spec.Version)
		}
		cond := readyCondition(obj)
		if cond == nil || cond.Status != metav1.ConditionTrue {
			return fmt.Sprintf("Ready=%+v", cond)
		}
		if reason != "" && cond.Reason != reason {
			return fmt.Sprintf("Ready reason=%s", cond.Reason)
		}
		if reason == "" && (cond.Reason == "VersionDeprecated" || cond.Reason == "UpgradeBlocked") {
			return fmt.Sprintf("Ready reason=%s", cond.Reason)
		}
		if img := v.serverImage(ctx); img != imagesRepo+":"+version {
			return fmt.Sprintf("server image=%q", img)
		}
		return ""
	}
}

func (v vuClients) bannerShown(want string) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		data := v.argocdCM(ctx)
		content := data["ui.bannercontent"]
		switch {
		case want != "" && !strings.Contains(content, want):
			return fmt.Sprintf("ui.bannercontent=%q, want it to contain %q", content, want)
		case want != "" && (data["ui.bannerpermanent"] != "true" || data["ui.bannerposition"] != "top"):
			return fmt.Sprintf("bannerpermanent=%q bannerposition=%q", data["ui.bannerpermanent"], data["ui.bannerposition"])
		case want == "" && content != "":
			return fmt.Sprintf("banner still shown: %q", content)
		}
		return ""
	}
}

// updateCR applies mutate to the ArgoCD CR (spec/metadata), retrying on conflicts.
func (v vuClients) updateCR(ctx context.Context, t *testing.T, mutate func(*apiv1alpha1.ArgoCD)) {
	t.Helper()
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		obj, err := v.cr(ctx)
		if err != nil {
			return err
		}
		mutate(obj)
		return v.onboarding.Update(ctx, obj)
	}); err != nil {
		t.Fatalf("updating ArgoCD CR: %v", err)
	}
}

// TestVersionUpdates checks the version update strategy end to end with real
// charts and images:
//
//  1. Install v3.5.4.
//  2. A new patch v3.5.5 is rolled out automatically and written to spec.
//  3. A new minor v3.6.1 alone does not trigger an upgrade.
//  4. An end-of-life date on v3.5 shows the banner with the date.
//  5. Removing the date removes the banner.
//  6. Date passed, but the only higher line also has a date: blocked.
//  7. Once v3.6 has no date, the instance moves to v3.6.1; banner removed.
//  8. A GitOps-style revert of spec.version is upgraded again at once.
//  9. A broken patch v3.6.2 fails, Flux rolls back, the CR is kept.
//  10. Fixing the patch recovers to Ready on v3.6.2.
func TestVersionUpdates(t *testing.T) {
	var v vuClients

	feature := features.New("version updates").
		Setup(func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if err := apiv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
				t.Fatal(err)
			}
			setProviderConfigVersions(ctx, t, c, vuVersion(t, vuV354, vuChart354, "", nil))
			return ctx
		}).
		Setup(providers.CreateMCP(versionUpdatesName, wait.WithTimeout(15*time.Minute))).
		Assess("1. install v3.5.4", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			v = newVUClients(ctx, t, c)
			obj := &apiv1alpha1.ArgoCD{ObjectMeta: metav1.ObjectMeta{Name: versionUpdatesName, Namespace: "default"}}
			obj.Spec.Version = vuV354
			if err := v.onboarding.Create(ctx, obj); err != nil {
				t.Fatalf("creating ArgoCD CR: %v", err)
			}
			eventually(ctx, t, 15*time.Minute, "v3.5.4 Ready", v.specIs(vuV354, ""))
			return ctx
		}).
		Assess("2. new patch is rolled out automatically", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV354, vuChart354, "", nil),
				vuVersion(t, vuV355, vuChart355, "", nil))
			eventually(ctx, t, 10*time.Minute, "patch roll to v3.5.5", v.specIs(vuV355, ""))

			repo := &sourcev1.OCIRepository{}
			if err := v.platform.Get(ctx, client.ObjectKey{Name: "argocd", Namespace: stableTenantNamespace(t, versionUpdatesName, "default")}, repo); err != nil {
				t.Fatalf("getting OCIRepository: %v", err)
			}
			if repo.Spec.Reference == nil || repo.Spec.Reference.Tag != vuChart355 {
				t.Errorf("OCIRepository tag = %+v, want %s", repo.Spec.Reference, vuChart355)
			}
			return ctx
		}).
		Assess("3. a new minor alone does not upgrade", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV355, vuChart355, "", nil),
				vuVersion(t, vuV361, vuChart361, "", nil))
			stays(ctx, t, 45*time.Second, "no minor upgrade while supported", v.specIs(vuV355, ""))
			return ctx
		}).
		Assess("4. an end-of-life date shows the banner", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV355, vuChart355, vuFuture(), nil),
				vuVersion(t, vuV361, vuChart361, "", nil))
			eventually(ctx, t, 10*time.Minute, "Ready/VersionDeprecated on v3.5.5", v.specIs(vuV355, "VersionDeprecated"))
			eventually(ctx, t, 5*time.Minute, "banner with the date", v.bannerShown("v3.5 reaches its end of life on "+vuFuture()))
			return ctx
		}).
		Assess("5. removing the date removes the banner", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV355, vuChart355, "", nil),
				vuVersion(t, vuV361, vuChart361, "", nil))
			eventually(ctx, t, 10*time.Minute, "plain Ready on v3.5.5", v.specIs(vuV355, ""))
			eventually(ctx, t, 5*time.Minute, "banner removed", v.bannerShown(""))
			return ctx
		}).
		Assess("6. date passed without a higher line free of dates is blocked", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV355, vuChart355, vuPast(), nil),
				vuVersion(t, vuV361, vuChart361, vuFuture(), nil))
			eventually(ctx, t, 10*time.Minute, "Ready/UpgradeBlocked on v3.5.5", v.specIs(vuV355, "UpgradeBlocked"))
			eventually(ctx, t, 5*time.Minute, "banner kept while blocked", v.bannerShown("v3.5 reached its end of life on "+vuPast()))
			return ctx
		}).
		Assess("7. once v3.6 has no date, the instance moves to it", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV355, vuChart355, vuPast(), nil),
				vuVersion(t, vuV361, vuChart361, "", nil))
			eventually(ctx, t, 15*time.Minute, "forced upgrade to v3.6.1", v.specIs(vuV361, ""))
			eventually(ctx, t, 5*time.Minute, "banner removed after move", v.bannerShown(""))
			return ctx
		}).
		Assess("8. a reverted spec.version is upgraded again at once", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			v.updateCR(ctx, t, func(obj *apiv1alpha1.ArgoCD) { obj.Spec.Version = vuV355 })
			eventually(ctx, t, 2*time.Minute, "spec.version back to v3.6.1", func(ctx context.Context) string {
				obj, err := v.cr(ctx)
				if err != nil {
					return err.Error()
				}
				if obj.Spec.Version != vuV361 {
					return fmt.Sprintf("spec.version=%s", obj.Spec.Version)
				}
				return ""
			})
			eventually(ctx, t, 10*time.Minute, "Ready on v3.6.1", v.specIs(vuV361, ""))
			return ctx
		}).
		Assess("9. a failed patch upgrade is rolled back and the CR is kept", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			// A negative replica count is rejected by the API server, so the
			// Helm upgrade fails fast and Flux rolls back after its retries.
			broken := map[string]any{"server": map[string]any{"replicas": -1}}
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV361, vuChart361, "", nil),
				vuVersion(t, vuV362, vuChart362, "", broken))
			eventually(ctx, t, 20*time.Minute, "Failed/UpgradeFailed", func(ctx context.Context) string {
				obj, err := v.cr(ctx)
				if err != nil {
					return err.Error()
				}
				if obj.Spec.Version != vuV362 {
					return fmt.Sprintf("spec.version=%s", obj.Spec.Version)
				}
				cond := readyCondition(obj)
				if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != "UpgradeFailed" {
					return fmt.Sprintf("Ready=%+v", cond)
				}
				return ""
			})
			obj, err := v.cr(ctx)
			if err != nil || !obj.DeletionTimestamp.IsZero() {
				t.Fatalf("ArgoCD CR must still exist and not be deleting: err=%v deletionTimestamp=%v", err, obj.DeletionTimestamp)
			}
			if img := v.serverImage(ctx); img != imagesRepo+":"+vuV361 {
				t.Errorf("after rollback server image = %q, want %s:%s", img, imagesRepo, vuV361)
			}
			return ctx
		}).
		Assess("10. fixing the patch recovers", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			setProviderConfigVersions(ctx, t, c,
				vuVersion(t, vuV361, vuChart361, "", nil),
				vuVersion(t, vuV362, vuChart362, "", nil))
			eventually(ctx, t, 15*time.Minute, "Ready on v3.6.2", v.specIs(vuV362, ""))
			return ctx
		}).
		Teardown(func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			onboarding, err := clusterutils.OnboardingConfig()
			if err != nil {
				t.Logf("teardown: onboarding config: %v", err)
				return ctx
			}
			_ = apiv1alpha1.AddToScheme(onboarding.Client().Resources().GetScheme())
			obj := &apiv1alpha1.ArgoCD{ObjectMeta: metav1.ObjectMeta{Name: versionUpdatesName, Namespace: "default"}}
			if err := onboarding.Client().Resources().Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
				t.Logf("teardown: deleting ArgoCD CR: %v", err)
			}
			if err := wait.For(conditions.New(onboarding.Client().Resources()).ResourceDeleted(obj), wait.WithTimeout(10*time.Minute)); err != nil {
				t.Logf("teardown: ArgoCD CR not deleted in time: %v", err)
			}
			return ctx
		}).
		Teardown(providers.DeleteMCP(versionUpdatesName, wait.WithTimeout(5*time.Minute))).
		Teardown(func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			pc := &apiv1alpha1.ProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: "argocd"}}
			if err := c.Client().Resources().Delete(ctx, pc); err != nil && !apierrors.IsNotFound(err) {
				t.Logf("teardown: deleting ProviderConfig: %v", err)
			}
			return ctx
		})

	testenv.Test(t, feature.Feature())
}
