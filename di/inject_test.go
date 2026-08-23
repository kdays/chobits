package di

import (
	"errors"
	"testing"
)

type sampleDeps struct {
	Component *sampleComponent
	Missing   *closeComponent `di:"optional"`
}

type markedBag struct {
	In
	Component *sampleComponent
}

type wiredHandler struct {
	deps *sampleDeps
}

func newWiredHandler(deps *sampleDeps) *wiredHandler {
	return &wiredHandler{deps: deps}
}

func newMarkedHandler(bag *markedBag) *wiredHandler {
	return &wiredHandler{deps: &sampleDeps{Component: bag.Component}}
}

func newFromComponent(component *sampleComponent) *wiredHandler {
	return &wiredHandler{deps: &sampleDeps{Component: component}}
}

type fieldHandler struct {
	Component *sampleComponent
}

func TestAutowireStructFillsHandlerFields(t *testing.T) {
	container := New()
	component := &sampleComponent{name: "struct"}
	MustRegister(container, component)

	got := AutowireStruct[fieldHandler](container)
	if got.Component != component {
		t.Fatal("handler fields not injected")
	}
	resolved, err := Resolve[*fieldHandler](container)
	if err != nil || resolved != got {
		t.Fatalf("registered handler: %v %p", err, resolved)
	}
}

func TestAutowireFillsDepsBag(t *testing.T) {
	container := New()
	component := &sampleComponent{name: "wired"}
	MustRegister(container, component)

	Autowire(container, newWiredHandler)

	handler, err := Resolve[*wiredHandler](container)
	if err != nil {
		t.Fatal(err)
	}
	if handler.deps == nil || handler.deps.Component != component {
		t.Fatalf("deps not injected: %+v", handler.deps)
	}
	if handler.deps.Missing != nil {
		t.Fatal("missing optional field should stay nil")
	}
}

func TestConstructFillsDiInBag(t *testing.T) {
	container := New()
	component := &sampleComponent{name: "in"}
	MustRegister(container, component)

	handler := Construct[*wiredHandler](container, newMarkedHandler)
	if handler.deps.Component != component {
		t.Fatal("di.In bag was not filled")
	}
}

func TestConstructResolvesNonBagArg(t *testing.T) {
	container := New()
	component := &sampleComponent{name: "direct"}
	MustRegister(container, component)

	handler := Construct[*wiredHandler](container, newFromComponent)
	if handler.deps.Component != component {
		t.Fatal("direct constructor arg was not resolved")
	}
}

func TestInjectRequiredField(t *testing.T) {
	type requiredDeps struct {
		Component *sampleComponent `di:"required"`
	}
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for required field")
		}
	}()
	_ = Inject[requiredDeps](New())
}

func TestInjectSkipsUnregisteredNonRequired(t *testing.T) {
	deps := Inject[sampleDeps](New())
	if deps.Component != nil {
		t.Fatal("expected zero field")
	}
}

func TestAutowireDuplicatePanics(t *testing.T) {
	container := New()
	MustRegister(container, &sampleComponent{name: "x"})
	Autowire(container, newWiredHandler)
	defer func() {
		if recover() == nil {
			t.Fatal("expected duplicate panic")
		}
	}()
	Autowire(container, newWiredHandler)
}

func TestConstructErrorReturn(t *testing.T) {
	ctor := func(deps *sampleDeps) (*wiredHandler, error) {
		return nil, errors.New("boom")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic from constructor error")
		}
	}()
	_ = Construct[*wiredHandler](New(), ctor)
}

func TestDoesNotFillNonDepsStruct(t *testing.T) {
	type notABag struct {
		Component *sampleComponent
	}
	ctor := func(bag *notABag) *wiredHandler {
		if bag != nil && bag.Component != nil {
			t.Fatal("non-Deps struct should not be field-filled")
		}
		return &wiredHandler{}
	}
	container := New()
	MustRegister(container, &sampleComponent{name: "x"})
	_ = Construct[*wiredHandler](container, ctor)
}
