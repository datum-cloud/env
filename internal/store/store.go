// Package store reads and writes an app's ConfigMaps and Secrets.
package store

import (
	"context"
	"fmt"

	"go.datum.net/env/internal/envset"
)

// AppLabel marks an object as part of an app; its value is the app name.
const AppLabel = "env.datum.net/app"

// Namespace is the only namespace datumctl supports.
const Namespace = "default"

// AppSummary is one app and how many keys each kind holds across all of the
// app's objects.
type AppSummary struct {
	Name          string
	ConfigMapKeys int
	SecretKeys    int
}

// Store is everything the commands need from the API. Values are plaintext;
// implementations handle Secret encoding.
type Store interface {
	// List returns every ConfigMap and Secret labelled AppLabel=app, in
	// envset.Sort order. No objects is not an error.
	List(ctx context.Context, app string) ([]envset.Source, error)

	// Apps returns one summary per distinct AppLabel value, sorted by Name.
	Apps(ctx context.Context) ([]AppSummary, error)

	// Get returns the named object, or nil and no error when it does not
	// exist. An app's objects are named after the app, so an object of that
	// name not labelled AppLabel=name is a *NotInAppError.
	Get(ctx context.Context, kind envset.Kind, name string) (*envset.Source, error)

	// SetKeys creates the object, labelled AppLabel=app, when it does not
	// exist, and otherwise merges data into it, leaving other keys alone. It
	// reports whether it created the object. An existing object not labelled
	// AppLabel=app is a *NotInAppError and nothing is written.
	SetKeys(ctx context.Context, kind envset.Kind, name, app string, data map[string]string) (created bool, err error)

	// RemoveKeys deletes keys from an existing object, leaving other keys
	// alone. Keys the object does not hold are ignored. The object is kept even
	// when it ends up empty.
	RemoveKeys(ctx context.Context, kind envset.Kind, name string, keys []string) error
}

// NotInAppError is an object with the app's name that does not carry the
// app's label, so `run` would never read it. Commands refuse to touch it.
type NotInAppError struct {
	Kind envset.Kind
	Name string
	App  string
}

func (e *NotInAppError) Error() string {
	return fmt.Sprintf("%s %s exists but is not part of app %s (it lacks the label %s=%s); refusing to touch it",
		e.Kind, e.Name, e.App, AppLabel, e.App)
}
