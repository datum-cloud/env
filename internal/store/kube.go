package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"go.datum.net/env/internal/envset"
)

// Kube is the Store backed by a project's control plane.
type Kube struct {
	client kubernetes.Interface
}

// NewKube wraps a clientset. Tests pass k8s.io/client-go/kubernetes/fake.
func NewKube(c kubernetes.Interface) *Kube { return &Kube{client: c} }

var _ Store = (*Kube)(nil)

// listLimit is the page size for every list call.
const listLimit = 500

// List uses a label selector AppLabel=app on both kinds, paging with Limit 500
// and Continue until done.
func (k *Kube) List(ctx context.Context, app string) ([]envset.Source, error) {
	sel := AppLabel + "=" + app
	cms, err := k.listConfigMaps(ctx, sel)
	if err != nil {
		return nil, err
	}
	secs, err := k.listSecrets(ctx, sel)
	if err != nil {
		return nil, err
	}
	sort.Slice(cms, func(i, j int) bool { return cms[i].Name < cms[j].Name })
	sort.Slice(secs, func(i, j int) bool { return secs[i].Name < secs[j].Name })

	out := make([]envset.Source, 0, len(cms)+len(secs))
	for i := range cms {
		out = append(out, configMapSource(&cms[i]))
	}
	for i := range secs {
		out = append(out, secretSource(&secs[i]))
	}
	return out, nil
}

// Apps lists both kinds with the selector AppLabel (label exists), paging as
// List does, and counts keys per app.
func (k *Kube) Apps(ctx context.Context) ([]AppSummary, error) {
	cms, err := k.listConfigMaps(ctx, AppLabel)
	if err != nil {
		return nil, err
	}
	secs, err := k.listSecrets(ctx, AppLabel)
	if err != nil {
		return nil, err
	}

	byName := map[string]*AppSummary{}
	summary := func(app string) *AppSummary {
		s := byName[app]
		if s == nil {
			s = &AppSummary{Name: app}
			byName[app] = s
		}
		return s
	}
	for i := range cms {
		if app := cms[i].Labels[AppLabel]; app != "" {
			summary(app).ConfigMapKeys += len(cms[i].Data)
		}
	}
	for i := range secs {
		if app := secs[i].Labels[AppLabel]; app != "" {
			summary(app).SecretKeys += len(secs[i].Data)
		}
	}

	out := make([]AppSummary, 0, len(byName))
	for _, s := range byName {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get maps a NotFound error to (nil, nil).
func (k *Kube) Get(ctx context.Context, kind envset.Kind, name string) (*envset.Source, error) {
	switch kind {
	case envset.ConfigMap:
		cm, err := k.client.CoreV1().ConfigMaps(Namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("getting %s %s: %w", kind, name, err)
		}
		if cm.Labels[AppLabel] != name {
			return nil, &NotInAppError{Kind: kind, Name: name, App: name}
		}
		src := configMapSource(cm)
		return &src, nil
	case envset.Secret:
		s, err := k.client.CoreV1().Secrets(Namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("getting %s %s: %w", kind, name, err)
		}
		if s.Labels[AppLabel] != name {
			return nil, &NotInAppError{Kind: kind, Name: name, App: name}
		}
		src := secretSource(s)
		return &src, nil
	}
	return nil, unknownKind(kind)
}

// SetKeys creates the object (Secret type Opaque) with the label when it does
// not exist. Otherwise it sends a JSON merge patch
// {"data":{"K":"V",...}} (Secret values base64-encoded). A create that races
// and gets AlreadyExists falls back to the patch.
func (k *Kube) SetKeys(ctx context.Context, kind envset.Kind, name, app string, data map[string]string) (bool, error) {
	if err := checkKind(kind); err != nil {
		return false, err
	}
	label, exists, err := k.appLabel(ctx, kind, name)
	if err != nil {
		return false, err
	}
	if !exists {
		err := k.create(ctx, kind, name, app, data)
		if err == nil {
			return true, nil
		}
		if !apierrors.IsAlreadyExists(err) {
			return false, fmt.Errorf("creating %s %s: %w", kind, name, err)
		}
		// Lost a race with another writer: merge into the object they made,
		// but only if it belongs to this app.
		if label, _, err = k.appLabel(ctx, kind, name); err != nil {
			return false, err
		}
	}
	if label != app {
		return false, &NotInAppError{Kind: kind, Name: name, App: app}
	}
	if len(data) == 0 {
		return false, nil
	}
	values := make(map[string]any, len(data))
	for key, v := range data {
		if kind == envset.Secret {
			values[key] = []byte(v) // encoding/json base64-encodes []byte
		} else {
			values[key] = v
		}
	}
	if err := k.patchData(ctx, kind, name, values); err != nil {
		return false, err
	}
	return false, nil
}

// RemoveKeys sends a JSON merge patch {"data":{"K":null,...}}.
func (k *Kube) RemoveKeys(ctx context.Context, kind envset.Kind, name string, keys []string) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	values := make(map[string]any, len(keys))
	for _, key := range keys {
		values[key] = nil
	}
	return k.patchData(ctx, kind, name, values)
}

// patchData sends a merge patch {"data": values} to the named object.
func (k *Kube) patchData(ctx context.Context, kind envset.Kind, name string, values map[string]any) error {
	body, err := json.Marshal(map[string]any{"data": values})
	if err != nil {
		return fmt.Errorf("encoding patch for %s %s: %w", kind, name, err)
	}
	switch kind {
	case envset.ConfigMap:
		_, err = k.client.CoreV1().ConfigMaps(Namespace).Patch(ctx, name, types.MergePatchType, body, metav1.PatchOptions{})
	case envset.Secret:
		_, err = k.client.CoreV1().Secrets(Namespace).Patch(ctx, name, types.MergePatchType, body, metav1.PatchOptions{})
	default:
		return unknownKind(kind)
	}
	if err != nil {
		return fmt.Errorf("patching %s %s: %w", kind, name, err)
	}
	return nil
}

// appLabel returns the object's AppLabel value and whether it exists. A
// NotFound is ("", false, nil).
func (k *Kube) appLabel(ctx context.Context, kind envset.Kind, name string) (string, bool, error) {
	var labels map[string]string
	var err error
	switch kind {
	case envset.ConfigMap:
		var cm *corev1.ConfigMap
		if cm, err = k.client.CoreV1().ConfigMaps(Namespace).Get(ctx, name, metav1.GetOptions{}); err == nil {
			labels = cm.Labels
		}
	case envset.Secret:
		var s *corev1.Secret
		if s, err = k.client.CoreV1().Secrets(Namespace).Get(ctx, name, metav1.GetOptions{}); err == nil {
			labels = s.Labels
		}
	default:
		return "", false, unknownKind(kind)
	}
	if apierrors.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("getting %s %s: %w", kind, name, err)
	}
	return labels[AppLabel], true, nil
}

// create makes the object with the app label and the given data.
func (k *Kube) create(ctx context.Context, kind envset.Kind, name, app string, data map[string]string) error {
	meta := metav1.ObjectMeta{
		Name:      name,
		Namespace: Namespace,
		Labels:    map[string]string{AppLabel: app},
	}
	var err error
	switch kind {
	case envset.ConfigMap:
		cm := &corev1.ConfigMap{ObjectMeta: meta, Data: copyStrings(data)}
		_, err = k.client.CoreV1().ConfigMaps(Namespace).Create(ctx, cm, metav1.CreateOptions{})
	case envset.Secret:
		s := &corev1.Secret{ObjectMeta: meta, Type: corev1.SecretTypeOpaque, Data: secretBytes(data)}
		_, err = k.client.CoreV1().Secrets(Namespace).Create(ctx, s, metav1.CreateOptions{})
	default:
		return unknownKind(kind)
	}
	return err
}

func (k *Kube) listConfigMaps(ctx context.Context, sel string) ([]corev1.ConfigMap, error) {
	items, err := listAll(ctx, sel, func(ctx context.Context, opts metav1.ListOptions) ([]corev1.ConfigMap, string, error) {
		l, err := k.client.CoreV1().ConfigMaps(Namespace).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing configmaps with selector %s: %w", sel, err)
	}
	return items, nil
}

func (k *Kube) listSecrets(ctx context.Context, sel string) ([]corev1.Secret, error) {
	items, err := listAll(ctx, sel, func(ctx context.Context, opts metav1.ListOptions) ([]corev1.Secret, string, error) {
		l, err := k.client.CoreV1().Secrets(Namespace).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.Continue, nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing secrets with selector %s: %w", sel, err)
	}
	return items, nil
}

// listAll pages through a list call until the server returns no continue token.
func listAll[T any](ctx context.Context, sel string, fetch func(context.Context, metav1.ListOptions) ([]T, string, error)) ([]T, error) {
	opts := metav1.ListOptions{LabelSelector: sel, Limit: listLimit}
	var all []T
	for {
		items, cont, err := fetch(ctx, opts)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if cont == "" {
			return all, nil
		}
		opts.Continue = cont
	}
}

func configMapSource(cm *corev1.ConfigMap) envset.Source {
	return envset.Source{Kind: envset.ConfigMap, Name: cm.Name, Data: copyStrings(cm.Data)}
}

func secretSource(s *corev1.Secret) envset.Source {
	data := make(map[string]string, len(s.Data))
	for k, v := range s.Data {
		data[k] = string(v)
	}
	return envset.Source{Kind: envset.Secret, Name: s.Name, Data: data}
}

func secretBytes(data map[string]string) map[string][]byte {
	out := make(map[string][]byte, len(data))
	for k, v := range data {
		out[k] = []byte(v)
	}
	return out
}

func copyStrings(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func checkKind(kind envset.Kind) error {
	switch kind {
	case envset.ConfigMap, envset.Secret:
		return nil
	}
	return unknownKind(kind)
}

func unknownKind(kind envset.Kind) error {
	return fmt.Errorf("unknown kind %q", string(kind))
}
