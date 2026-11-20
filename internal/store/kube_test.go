package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"go.datum.net/env/internal/envset"
)

func cmObj(name, app string, data map[string]string, extra ...map[string]string) *corev1.ConfigMap {
	labels := map[string]string{}
	if app != "" {
		labels[AppLabel] = app
	}
	for _, e := range extra {
		for k, v := range e {
			labels[k] = v
		}
	}
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: Namespace, Labels: labels},
		Data:       data,
	}
}

func secObj(name, app string, data map[string][]byte) *corev1.Secret {
	labels := map[string]string{}
	if app != "" {
		labels[AppLabel] = app
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: Namespace, Labels: labels},
		Data:       data,
	}
}

func newTestKube(objs ...runtime.Object) (*Kube, *fake.Clientset) {
	cs := fake.NewClientset(objs...)
	return NewKube(cs), cs
}

func TestListReturnsLabelledObjectsOfAppSorted(t *testing.T) {
	k, _ := newTestKube(
		cmObj("web", "web", map[string]string{"A": "1"}),
		cmObj("api", "web", map[string]string{"B": "2"}),
		cmObj("other", "other", map[string]string{"C": "3"}),
		cmObj("stray", "", map[string]string{"D": "4"}),
		secObj("web", "web", map[string][]byte{"P": []byte("p@ss")}),
		secObj("aaa", "web", map[string][]byte{"Q": []byte("q")}),
		secObj("unlabelled", "", map[string][]byte{"R": []byte("r")}),
	)

	got, err := k.List(context.Background(), "web")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []envset.Source{
		{Kind: envset.ConfigMap, Name: "api", Data: map[string]string{"B": "2"}},
		{Kind: envset.ConfigMap, Name: "web", Data: map[string]string{"A": "1"}},
		{Kind: envset.Secret, Name: "aaa", Data: map[string]string{"Q": "q"}},
		{Kind: envset.Secret, Name: "web", Data: map[string]string{"P": "p@ss"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %+v\nwant %+v", got, want)
	}
}

func TestListEmptyIsNoError(t *testing.T) {
	k, _ := newTestKube()
	got, err := k.List(context.Background(), "nothing")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("List = %+v, want empty", got)
	}
}

func TestListUsesAppSelectorAndPagesUntilContinueEmpty(t *testing.T) {
	k, cs := newTestKube()
	calls := 0
	cs.PrependReactor("list", "configmaps", func(action clienttesting.Action) (bool, runtime.Object, error) {
		calls++
		sel := action.(clienttesting.ListAction).GetListRestrictions().Labels.String()
		if sel != AppLabel+"=web" {
			t.Errorf("selector = %q, want %q", sel, AppLabel+"=web")
		}
		switch calls {
		case 1:
			return true, &corev1.ConfigMapList{
				ListMeta: metav1.ListMeta{Continue: "page2"},
				Items:    []corev1.ConfigMap{*cmObj("one", "web", map[string]string{"A": "1"})},
			}, nil
		default:
			return true, &corev1.ConfigMapList{
				Items: []corev1.ConfigMap{*cmObj("two", "web", map[string]string{"B": "2"})},
			}, nil
		}
	})

	got, err := k.List(context.Background(), "web")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if calls != 2 {
		t.Fatalf("configmap list calls = %d, want 2", calls)
	}
	if len(got) != 2 || got[0].Name != "one" || got[1].Name != "two" {
		t.Fatalf("List = %+v, want configmaps one, two", got)
	}
}

func TestAppsCountsKeysAcrossKinds(t *testing.T) {
	k, _ := newTestKube(
		cmObj("web", "web", map[string]string{"A": "1", "B": "2"}),
		secObj("web", "web", map[string][]byte{"P": []byte("x")}),
		cmObj("api", "api", map[string]string{"C": "3"}),
		cmObj("loose", "", map[string]string{"X": "1", "Y": "2", "Z": "3", "W": "4", "V": "5"}),
		secObj("loose", "", map[string][]byte{"S": []byte("s")}),
	)

	got, err := k.Apps(context.Background())
	if err != nil {
		t.Fatalf("Apps: %v", err)
	}
	want := []AppSummary{
		{Name: "api", ConfigMapKeys: 1, SecretKeys: 0},
		{Name: "web", ConfigMapKeys: 2, SecretKeys: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Apps = %+v\nwant %+v", got, want)
	}
}

func TestGetExistingMissingAndUnknownKind(t *testing.T) {
	k, _ := newTestKube(
		cmObj("web", "web", map[string]string{"A": "1"}),
		secObj("web", "web", map[string][]byte{"P": []byte("p@ss")}),
	)
	ctx := context.Background()

	cm, err := k.Get(ctx, envset.ConfigMap, "web")
	if err != nil || cm == nil {
		t.Fatalf("Get configmap = %+v, %v", cm, err)
	}
	if want := (envset.Source{Kind: envset.ConfigMap, Name: "web", Data: map[string]string{"A": "1"}}); !reflect.DeepEqual(*cm, want) {
		t.Fatalf("Get configmap = %+v, want %+v", *cm, want)
	}

	sec, err := k.Get(ctx, envset.Secret, "web")
	if err != nil || sec == nil || sec.Data["P"] != "p@ss" {
		t.Fatalf("Get secret = %+v, %v", sec, err)
	}

	missing, err := k.Get(ctx, envset.Secret, "nope")
	if missing != nil || err != nil {
		t.Fatalf("Get missing = %+v, %v; want nil, nil", missing, err)
	}

	_, err = k.Get(ctx, envset.Kind("bogus"), "web")
	if err == nil || err.Error() != `unknown kind "bogus"` {
		t.Fatalf("Get unknown kind err = %v", err)
	}
}

func TestSetKeysCreatesWithLabelAndOpaqueType(t *testing.T) {
	k, cs := newTestKube()
	ctx := context.Background()

	created, err := k.SetKeys(ctx, envset.ConfigMap, "web", "web", map[string]string{"A": "1"})
	if err != nil || !created {
		t.Fatalf("SetKeys configmap = %v, %v; want true, nil", created, err)
	}
	cm, err := cs.CoreV1().ConfigMaps(Namespace).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get configmap: %v", err)
	}
	if cm.Labels[AppLabel] != "web" || cm.Data["A"] != "1" {
		t.Fatalf("configmap = labels %v data %v", cm.Labels, cm.Data)
	}

	created, err = k.SetKeys(ctx, envset.Secret, "web", "web", map[string]string{"P": "p@ss"})
	if err != nil || !created {
		t.Fatalf("SetKeys secret = %v, %v; want true, nil", created, err)
	}
	s, err := cs.CoreV1().Secrets(Namespace).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get secret: %v", err)
	}
	if s.Labels[AppLabel] != "web" || s.Type != corev1.SecretTypeOpaque {
		t.Fatalf("secret labels %v type %q", s.Labels, s.Type)
	}
	if string(s.Data["P"]) != "p@ss" {
		t.Fatalf("secret P = %q, want p@ss", s.Data["P"])
	}
}

func TestSetKeysMergesExistingAndKeepsLabels(t *testing.T) {
	ctx := context.Background()
	k, _ := newTestKube(
		cmObj("web", "web", map[string]string{"Old": "x", "Changed": "old"}, map[string]string{"team": "a"}),
		secObj("web", "web", map[string][]byte{"Keep": []byte("k"), "Changed": []byte("old")}),
	)

	created, err := k.SetKeys(ctx, envset.ConfigMap, "web", "web", map[string]string{"Changed": "new", "New": "y"})
	if err != nil || created {
		t.Fatalf("SetKeys configmap = %v, %v; want false, nil", created, err)
	}
	cm, _ := k.Get(ctx, envset.ConfigMap, "web")
	want := map[string]string{"Old": "x", "Changed": "new", "New": "y"}
	if !reflect.DeepEqual(cm.Data, want) {
		t.Fatalf("configmap data = %v, want %v", cm.Data, want)
	}

	created, err = k.SetKeys(ctx, envset.Secret, "web", "web", map[string]string{"DB": "p@ss", "Changed": "new"})
	if err != nil || created {
		t.Fatalf("SetKeys secret = %v, %v; want false, nil", created, err)
	}
	sec, _ := k.Get(ctx, envset.Secret, "web")
	wantSec := map[string]string{"Keep": "k", "Changed": "new", "DB": "p@ss"}
	if !reflect.DeepEqual(sec.Data, wantSec) {
		t.Fatalf("secret data = %v, want %v", sec.Data, wantSec)
	}

	// Labels are untouched on both objects.
	cmRaw, err := k.client.CoreV1().ConfigMaps(Namespace).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if cmRaw.Labels[AppLabel] != "web" || cmRaw.Labels["team"] != "a" {
		t.Fatalf("configmap labels changed: %v", cmRaw.Labels)
	}
	secRaw, err := k.client.CoreV1().Secrets(Namespace).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if secRaw.Labels[AppLabel] != "web" {
		t.Fatalf("secret labels changed: %v", secRaw.Labels)
	}
}

func TestSetKeysEmptyDataOnExistingMakesNoPatch(t *testing.T) {
	k, cs := newTestKube(cmObj("web", "web", map[string]string{"A": "1"}))
	created, err := k.SetKeys(context.Background(), envset.ConfigMap, "web", "web", nil)
	if err != nil || created {
		t.Fatalf("SetKeys = %v, %v; want false, nil", created, err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "patch" {
			t.Fatalf("unexpected patch action on empty SetKeys")
		}
	}
}

func TestSetKeysAlreadyExistsRaceFallsBackToPatch(t *testing.T) {
	ctx := context.Background()
	k, cs := newTestKube(cmObj("web", "web", map[string]string{"Old": "x"}))

	// The first get reports NotFound, as if the object did not exist yet; the
	// create then loses the race, so the object is merged into instead.
	gets := 0
	cs.PrependReactor("get", "configmaps", func(clienttesting.Action) (bool, runtime.Object, error) {
		gets++
		if gets == 1 {
			return true, nil, apierrors.NewNotFound(corev1.Resource("configmaps"), "web")
		}
		return false, nil, nil
	})
	cs.PrependReactor("create", "configmaps", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewAlreadyExists(corev1.Resource("configmaps"), "web")
	})

	created, err := k.SetKeys(ctx, envset.ConfigMap, "web", "web", map[string]string{"New": "y"})
	if err != nil {
		t.Fatalf("SetKeys: %v", err)
	}
	if created {
		t.Fatalf("created = true, want false after AlreadyExists")
	}
	cm, err := k.client.CoreV1().ConfigMaps(Namespace).Get(ctx, "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"Old": "x", "New": "y"}; !reflect.DeepEqual(cm.Data, want) {
		t.Fatalf("data = %v, want %v", cm.Data, want)
	}
	if cm.Labels[AppLabel] != "web" {
		t.Fatalf("labels = %v, want app label kept", cm.Labels)
	}
}

func TestRemoveKeysRemovesOnlyNamedKeysAndKeepsObject(t *testing.T) {
	ctx := context.Background()
	k, _ := newTestKube(
		cmObj("web", "web", map[string]string{"A": "1", "B": "2", "C": "3"}),
		secObj("web", "web", map[string][]byte{"P": []byte("p"), "Q": []byte("q")}),
	)

	if err := k.RemoveKeys(ctx, envset.ConfigMap, "web", []string{"A", "Missing"}); err != nil {
		t.Fatalf("RemoveKeys configmap: %v", err)
	}
	cm, err := k.Get(ctx, envset.ConfigMap, "web")
	if err != nil || cm == nil {
		t.Fatalf("configmap after remove = %+v, %v; want kept", cm, err)
	}
	if want := map[string]string{"B": "2", "C": "3"}; !reflect.DeepEqual(cm.Data, want) {
		t.Fatalf("configmap data = %v, want %v", cm.Data, want)
	}

	if err := k.RemoveKeys(ctx, envset.Secret, "web", []string{"P", "Q"}); err != nil {
		t.Fatalf("RemoveKeys secret: %v", err)
	}
	sec, err := k.Get(ctx, envset.Secret, "web")
	if err != nil || sec == nil {
		t.Fatalf("secret after removing all keys = %+v, %v; want kept", sec, err)
	}
	if len(sec.Data) != 0 {
		t.Fatalf("secret data = %v, want empty", sec.Data)
	}
}

func TestRemoveKeysEmptyKeysMakesNoCall(t *testing.T) {
	k, cs := newTestKube(cmObj("web", "web", map[string]string{"A": "1"}))
	if err := k.RemoveKeys(context.Background(), envset.ConfigMap, "web", nil); err != nil {
		t.Fatalf("RemoveKeys: %v", err)
	}
	for _, a := range cs.Actions() {
		if a.GetVerb() == "patch" {
			t.Fatalf("unexpected patch action on empty RemoveKeys")
		}
	}
}

func TestUnknownKindErrorsOnWrites(t *testing.T) {
	k, _ := newTestKube()
	ctx := context.Background()
	if _, err := k.SetKeys(ctx, envset.Kind("bogus"), "web", "web", map[string]string{"A": "1"}); err == nil || err.Error() != `unknown kind "bogus"` {
		t.Fatalf("SetKeys unknown kind err = %v", err)
	}
	if err := k.RemoveKeys(ctx, envset.Kind("bogus"), "web", []string{"A"}); err == nil || err.Error() != `unknown kind "bogus"` {
		t.Fatalf("RemoveKeys unknown kind err = %v", err)
	}
}

// secretValue is seeded into objects; no error may contain it.
const secretValue = "s3cr3t-VALUE"

func TestErrorsNeverContainValues(t *testing.T) {
	const value = secretValue
	ctx := context.Background()
	boom := errors.New("server unavailable")

	t.Run("patch on set", func(t *testing.T) {
		k, cs := newTestKube(secObj("web", "web", map[string][]byte{"P": []byte(value)}))
		cs.PrependReactor("patch", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, boom
		})
		_, err := k.SetKeys(ctx, envset.Secret, "web", "web", map[string]string{"P": value, "Q": value})
		assertErrNoValue(t, err)
	})

	t.Run("patch on remove", func(t *testing.T) {
		k, cs := newTestKube(secObj("web", "web", map[string][]byte{"P": []byte(value)}))
		cs.PrependReactor("patch", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, boom
		})
		err := k.RemoveKeys(ctx, envset.Secret, "web", []string{"P"})
		assertErrNoValue(t, err)
	})

	t.Run("create on set", func(t *testing.T) {
		k, cs := newTestKube()
		cs.PrependReactor("create", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, boom
		})
		_, err := k.SetKeys(ctx, envset.Secret, "web", "web", map[string]string{"P": value})
		assertErrNoValue(t, err)
	})

	t.Run("get", func(t *testing.T) {
		k, cs := newTestKube(secObj("web", "web", map[string][]byte{"P": []byte(value)}))
		cs.PrependReactor("get", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, boom
		})
		_, err := k.Get(ctx, envset.Secret, "web")
		assertErrNoValue(t, err)
		if err == nil || !strings.Contains(err.Error(), "getting secret web") {
			t.Fatalf("Get error = %v, want kind and name", err)
		}
	})

	t.Run("list", func(t *testing.T) {
		k, cs := newTestKube(secObj("web", "web", map[string][]byte{"P": []byte(value)}))
		cs.PrependReactor("list", "secrets", func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, boom
		})
		_, err := k.List(ctx, "web")
		assertErrNoValue(t, err)
	})
}

func assertErrNoValue(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error")
	}
	if strings.Contains(err.Error(), secretValue) {
		t.Fatalf("error contains a value: %q", err.Error())
	}
}

func TestNotInAppRefused(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		app  string // label on the existing objects; "" is unlabelled
	}{
		{"unlabelled", ""},
		{"other app", "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, cs := newTestKube(
				cmObj("web", tc.app, map[string]string{"A": "s3cr3t-VALUE"}),
				secObj("web", tc.app, map[string][]byte{"P": []byte("s3cr3t-VALUE")}),
			)
			for _, kind := range []envset.Kind{envset.ConfigMap, envset.Secret} {
				var nia *NotInAppError
				if _, err := k.Get(ctx, kind, "web"); !errors.As(err, &nia) {
					t.Fatalf("Get %s err = %v, want NotInAppError", kind, err)
				}
				created, err := k.SetKeys(ctx, kind, "web", "web", map[string]string{"B": "2"})
				if !errors.As(err, &nia) || created {
					t.Fatalf("SetKeys %s = %v, %v; want NotInAppError", kind, created, err)
				}
				if strings.Contains(err.Error(), "s3cr3t-VALUE") {
					t.Fatalf("error contains a value: %v", err)
				}
			}
			for _, a := range cs.Actions() {
				if a.GetVerb() == "patch" || a.GetVerb() == "create" {
					t.Fatalf("unexpected %s on %s", a.GetVerb(), a.GetResource().Resource)
				}
			}
		})
	}
}
