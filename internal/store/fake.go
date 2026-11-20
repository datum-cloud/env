package store

import (
	"context"
	"fmt"
	"sort"

	"go.datum.net/env/internal/envset"
)

// Fake is an in-memory Store for tests.
type Fake struct {
	// Objects, keyed by kind then name.
	Objects map[envset.Kind]map[string]*FakeObject
	// Err, when set, is returned by every method.
	Err error
	// FailRemove, when set, is returned by RemoveKeys only.
	FailRemove error
}

// FakeObject is one stored object.
type FakeObject struct {
	App  string // AppLabel value; "" means unlabelled
	Data map[string]string
}

// NewFake returns an empty Fake.
func NewFake() *Fake {
	return &Fake{Objects: map[envset.Kind]map[string]*FakeObject{
		envset.ConfigMap: {},
		envset.Secret:    {},
	}}
}

// Put stores an object directly, replacing any existing one.
func (f *Fake) Put(kind envset.Kind, name, app string, data map[string]string) {
	f.Objects[kind][name] = &FakeObject{App: app, Data: copyMap(data)}
}

func (f *Fake) List(_ context.Context, app string) ([]envset.Source, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	var out []envset.Source
	for kind, objs := range f.Objects {
		for name, o := range objs {
			if o.App == app {
				out = append(out, envset.Source{Kind: kind, Name: name, Data: copyMap(o.Data)})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == envset.ConfigMap
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (f *Fake) Apps(_ context.Context) ([]AppSummary, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	byName := map[string]*AppSummary{}
	for kind, objs := range f.Objects {
		for _, o := range objs {
			if o.App == "" {
				continue
			}
			s := byName[o.App]
			if s == nil {
				s = &AppSummary{Name: o.App}
				byName[o.App] = s
			}
			if kind == envset.ConfigMap {
				s.ConfigMapKeys += len(o.Data)
			} else {
				s.SecretKeys += len(o.Data)
			}
		}
	}
	out := make([]AppSummary, 0, len(byName))
	for _, s := range byName {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *Fake) Get(_ context.Context, kind envset.Kind, name string) (*envset.Source, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	o, ok := f.Objects[kind][name]
	if !ok {
		return nil, nil
	}
	if o.App != name {
		return nil, &NotInAppError{Kind: kind, Name: name, App: name}
	}
	return &envset.Source{Kind: kind, Name: name, Data: copyMap(o.Data)}, nil
}

func (f *Fake) SetKeys(_ context.Context, kind envset.Kind, name, app string, data map[string]string) (bool, error) {
	if f.Err != nil {
		return false, f.Err
	}
	o, ok := f.Objects[kind][name]
	if !ok {
		f.Put(kind, name, app, data)
		return true, nil
	}
	if o.App != app {
		return false, &NotInAppError{Kind: kind, Name: name, App: app}
	}
	for k, v := range data {
		o.Data[k] = v
	}
	return false, nil
}

func (f *Fake) RemoveKeys(_ context.Context, kind envset.Kind, name string, keys []string) error {
	if f.Err != nil {
		return f.Err
	}
	if f.FailRemove != nil {
		return f.FailRemove
	}
	o, ok := f.Objects[kind][name]
	if !ok {
		return fmt.Errorf("%s %s not found", kind, name)
	}
	for _, k := range keys {
		delete(o.Data, k)
	}
	return nil
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
