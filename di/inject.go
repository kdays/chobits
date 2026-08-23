package di

import (
	"fmt"
	"reflect"
	"strings"
)

// In marks a struct as an injection bag. Unregistered constructor arguments
// that embed In (or whose type name ends with Deps) are filled field-by-field
// from the container. Reflection runs at construction time, not per request.
type In struct{}

// Inject fills T from the container. T is typically a handler or *Deps struct:
// exported fields are resolved by type. Missing fields stay zero unless tagged `di:"required"`.
func Inject[T any](container *Container) T {
	value, err := fillType(container, reflect.TypeFor[T]())
	if err != nil {
		panic(err)
	}
	typed, ok := value.Interface().(T)
	if !ok {
		panic(fmt.Sprintf("di: inject %s got %T", reflect.TypeFor[T](), value.Interface()))
	}
	return typed
}

// Construct calls constructor, resolving each argument from the container.
// Unregistered *XxxDeps / di.In structs are filled by field type.
func Construct[T any](container *Container, constructor any) T {
	value := mustConstruct(container, constructor)
	typed, ok := value.(T)
	if !ok {
		panic(fmt.Sprintf("di: constructor %T does not return %s", constructor, reflect.TypeFor[T]()))
	}
	return typed
}

// Autowire constructs via constructor and registers the result without lifecycle
// hooks. Prefer AutowireStruct when the value is a handler with exported fields.
func Autowire(container *Container, constructor any) {
	if container == nil {
		panic("di: container is nil")
	}
	value := mustConstruct(container, constructor)
	if err := registerValue(container, value, false); err != nil {
		panic(err)
	}
}

// AutowireStruct allocates *T, fills exported fields from the container, and
// registers it without lifecycle hooks.
//
//	di.AutowireStruct[TopicHandler](c)
func AutowireStruct[T any](container *Container) *T {
	if container == nil {
		panic("di: container is nil")
	}
	value := Inject[*T](container)
	if err := registerValue(container, value, false); err != nil {
		panic(err)
	}
	return value
}

func mustConstruct(container *Container, constructor any) any {
	fn := reflect.ValueOf(constructor)
	fnType := fn.Type()
	if fnType == nil || fnType.Kind() != reflect.Func {
		panic(fmt.Sprintf("di: constructor is not a function: %T", constructor))
	}
	if fnType.IsVariadic() {
		panic(fmt.Sprintf("di: constructor must not be variadic: %T", constructor))
	}
	numOut := fnType.NumOut()
	if numOut != 1 && !(numOut == 2 && fnType.Out(1) == reflect.TypeFor[error]()) {
		panic(fmt.Sprintf("di: constructor must return T or (T, error): %T", constructor))
	}

	args := make([]reflect.Value, fnType.NumIn())
	resultType := fnType.Out(0)
	for i := 0; i < fnType.NumIn(); i++ {
		argType := fnType.In(i)
		if raw, ok := lookup(container, argType); ok {
			args[i] = valueAs(argType, raw)
			continue
		}
		if isInjectBag(argType) {
			filled, err := fillType(container, argType)
			if err != nil {
				panic(fmt.Sprintf("di: construct %s arg%d %s: %v", resultType, i, argType, err))
			}
			args[i] = filled
			continue
		}
		args[i] = reflect.Zero(argType)
	}

	out := fn.Call(args)
	if numOut == 2 && !out[1].IsNil() {
		panic(out[1].Interface())
	}
	if !out[0].IsValid() || (out[0].Kind() == reflect.Pointer && out[0].IsNil()) {
		panic(fmt.Sprintf("di: constructor returned nil: %T", constructor))
	}
	return out[0].Interface()
}

func fillType(container *Container, typ reflect.Type) (reflect.Value, error) {
	if typ == nil {
		return reflect.Value{}, fmt.Errorf("di: inject type is nil")
	}
	if raw, ok := lookup(container, typ); ok {
		return valueAs(typ, raw), nil
	}
	switch typ.Kind() {
	case reflect.Pointer:
		if typ.Elem().Kind() != reflect.Struct {
			return reflect.Zero(typ), nil
		}
		ptr := reflect.New(typ.Elem())
		if err := fillStruct(container, ptr.Elem()); err != nil {
			return reflect.Value{}, err
		}
		return ptr, nil
	case reflect.Struct:
		value := reflect.New(typ).Elem()
		if err := fillStruct(container, value); err != nil {
			return reflect.Value{}, err
		}
		return value, nil
	default:
		return reflect.Zero(typ), nil
	}
}

func fillStruct(container *Container, value reflect.Value) error {
	typ := value.Type()
	inType := reflect.TypeFor[In]()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		if field.Anonymous && (field.Type == inType || field.Type == reflect.PointerTo(inType)) {
			continue
		}
		tag := field.Tag.Get("di")
		if tag == "-" {
			continue
		}
		raw, ok := lookup(container, field.Type)
		if !ok {
			if tag == "required" {
				return fmt.Errorf("%s.%s (%s) is required", typ.Name(), field.Name, field.Type)
			}
			continue
		}
		value.Field(i).Set(valueAs(field.Type, raw))
	}
	return nil
}

func isInjectBag(typ reflect.Type) bool {
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return false
	}
	if strings.HasSuffix(typ.Name(), "Deps") {
		return true
	}
	inType := reflect.TypeFor[In]()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.Anonymous && (field.Type == inType || field.Type == reflect.PointerTo(inType)) {
			return true
		}
	}
	return false
}

func lookup(container *Container, typ reflect.Type) (any, bool) {
	if container == nil || typ == nil {
		return nil, false
	}
	container.mu.RLock()
	defer container.mu.RUnlock()
	value, ok := container.values[typ]
	return value, ok
}

func valueAs(typ reflect.Type, raw any) reflect.Value {
	if raw == nil {
		return reflect.Zero(typ)
	}
	value := reflect.ValueOf(raw)
	if !value.IsValid() {
		return reflect.Zero(typ)
	}
	if !value.Type().AssignableTo(typ) {
		panic(fmt.Sprintf("di: %s is not assignable to %s", value.Type(), typ))
	}
	return value
}

func registerValue(container *Container, value any, collectLifecycle bool) error {
	if value == nil {
		return fmt.Errorf("di: constructor returned nil")
	}
	typ := reflect.TypeOf(value)
	if typ == nil {
		return fmt.Errorf("component type is nil")
	}
	container.mu.Lock()
	defer container.mu.Unlock()
	if _, exists := container.values[typ]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicate, typ.String())
	}
	container.values[typ] = value
	if collectLifecycle {
		container.collectLifecycle(value)
	}
	return nil
}
