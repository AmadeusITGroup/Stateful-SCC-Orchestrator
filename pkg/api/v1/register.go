// ============================================================================
// Package v1 — Scheme Registration
//
// This file registers the SCCMigrationPlan custom resource types with the
// Kubernetes runtime scheme so that controller-runtime can serialise /
// deserialise them automatically.
// ============================================================================
package v1

import (
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

// ============================================================================
// Group / Version constants
// ============================================================================

const (
	// GroupName is the API group for the SCC orchestration CRDs.
	GroupName = "scc.poc"

	// Version is the API version.
	Version = "v1"
)

// SchemeGroupVersion is the GroupVersion used to register these objects.
var SchemeGroupVersion = schema.GroupVersion{
	Group:   GroupName,
	Version: Version,
}

// SchemeBuilder is used to add Go types to the GroupVersionResource scheme.
var SchemeBuilder = &scheme.Builder{
	GroupVersion: SchemeGroupVersion,
}

// AddToScheme adds the types in this group-version to the given scheme.
var AddToScheme = SchemeBuilder.AddToScheme

// ============================================================================
// init — register types at package initialisation
// ============================================================================
func init() {
	// Register our custom resource types with the scheme builder.
	SchemeBuilder.Register(&SCCMigrationPlan{}, &SCCMigrationPlanList{})
}

// Resource takes an unqualified resource name and returns a GroupResource.
// Useful for building RESTful paths.
func Resource(resource string) schema.GroupResource {
	return SchemeGroupVersion.WithResource(resource).GroupResource()
}

// Kind takes an unqualified kind name and returns a GroupKind.
func Kind(kind string) schema.GroupKind {
	return SchemeGroupVersion.WithKind(kind).GroupKind()
}

// ============================================================================
// Runtime Object Interface — required by controller-runtime
// ============================================================================

// DeepCopyObject returns a deep copy of the SCCMigrationPlan.
// This satisfies runtime.Object and is called by the API machinery during
// serialisation and informer cache operations.
func (in *SCCMigrationPlan) DeepCopyObject() runtime.Object {
	if in == nil {
		return nil
	}
	out := new(SCCMigrationPlan)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject returns a deep copy of the SCCMigrationPlanList.
func (in *SCCMigrationPlanList) DeepCopyObject() runtime.Object {
	if in == nil {
		return nil
	}
	out := new(SCCMigrationPlanList)
	in.DeepCopyInto(out)
	return out
}
