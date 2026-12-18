package js

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type wasmState struct {
	rt        wazero.Runtime
	instances map[int]api.Module
	nextID    int
}

func (r *Runtime) initWasmHost() {
	r.Register("__wasm", r.wasmCall)
}

func (r *Runtime) closeWasm() {
	if r.wasm != nil && r.wasm.rt != nil {
		_ = r.wasm.rt.Close(context.Background())
		r.wasm = nil
	}
}

func (r *Runtime) ensureWasm() *wasmState {
	if r.wasm == nil {
		r.wasm = &wasmState{
			rt:        wazero.NewRuntime(context.Background()),
			instances: map[int]api.Module{},
			nextID:    1,
		}
	}
	return r.wasm
}

func (r *Runtime) wasmCall(a []any) (any, error) {
	if len(a) == 0 {
		return nil, errors.New("__wasm: missing op")
	}
	op := toStr(a[0])
	ws := r.ensureWasm()
	ctx := context.Background()

	switch op {
	case "validate":
		if len(a) < 2 {
			return false, nil
		}
		raw, err := base64.StdEncoding.DecodeString(toStr(a[1]))
		if err != nil || len(raw) < 8 {
			return false, nil
		}
		cm, err := ws.rt.CompileModule(ctx, raw)
		if err != nil {
			return false, nil
		}
		_ = cm.Close(ctx)
		return true, nil

	case "instantiate":
		if len(a) < 2 {
			return nil, errors.New("__wasm: instantiate missing bytes")
		}
		raw, err := base64.StdEncoding.DecodeString(toStr(a[1]))
		if err != nil {
			return nil, fmt.Errorf("wasm decode: %w", err)
		}
		cm, err := ws.rt.CompileModule(ctx, raw)
		if err != nil {
			return nil, fmt.Errorf("wasm compile: %w", err)
		}
		id := ws.nextID
		ws.nextID++
		mod, err := ws.rt.InstantiateModule(ctx, cm, wazero.NewModuleConfig().WithName(fmt.Sprintf("js_wasm_%d", id)))
		if err != nil {
			_ = cm.Close(ctx)
			return nil, fmt.Errorf("wasm instantiate: %w", err)
		}
		ws.instances[id] = mod
		var fnNames []any
		for name := range cm.ExportedFunctions() {
			fnNames = append(fnNames, name)
		}
		return []any{id, fnNames}, nil

	case "call":
		if len(a) < 3 {
			return nil, errors.New("__wasm: call missing args")
		}
		id := toInt(a[1])
		name := toStr(a[2])
		mod := ws.instances[id]
		if mod == nil {
			return nil, fmt.Errorf("wasm: unknown instance %d", id)
		}
		fn := mod.ExportedFunction(name)
		if fn == nil {
			return nil, fmt.Errorf("wasm: unknown export %q", name)
		}
		params := make([]uint64, len(a)-3)
		for i := 3; i < len(a); i++ {
			params[i-3] = uint64(int64(toInt(a[i])))
		}
		res, err := fn.Call(ctx, params...)
		if err != nil {
			return nil, err
		}
		if len(res) == 0 {
			return nil, nil
		}
		return int(int32(res[0])), nil
	}
	return nil, fmt.Errorf("__wasm: unknown op %q", op)
}
