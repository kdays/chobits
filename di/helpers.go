package di

// Get resolves a component by type, returning the zero value of T when the
// component is absent or the container is nil. Use it for optional
// dependencies where a missing component is handled by the caller; use
// Resolve/MustResolve when absence is an error.
func Get[T any](container *Container) T {
	value, _ := Resolve[T](container)
	return value
}

// Provide eagerly constructs a component via factory, registers it (collecting
// any app lifecycle hooks), and returns the constructed value so it can be
// wired into other components immediately. It panics if a component of type T
// is already registered, matching MustRegister semantics.
func Provide[T any](container *Container, factory func() T) T {
	value := factory()
	MustRegister(container, value)
	return value
}
