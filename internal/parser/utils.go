package parser

import "go/ast"

func getParamList(fields *ast.FieldList) []Param {
	if fields == nil {
		return nil
	}
	var pars []Param
	if len(fields.List) < 1 {
		return nil
	}
	for _, field := range fields.List {
		if field.Names == nil {
			par := Param{}
			par.astGetParamType(field)
			pars = append(pars, par)
			continue
		}

		for _, name := range field.Names {
			par := Param{
				Name: name.Name,
			}
			par.astGetParamType(field)
			pars = append(pars, par)
			continue
		}
	}
	return pars
}

func (i *InterfaceSet) fixParamPackagePath(params []Param) {
	for idx := range params {
		name := params[idx].Package
		if name == "" || name == "UNDEFINED" {
			continue
		}
		if i.imports[name] == "" && len(i.unaliased) > 0 {
			i.resolveImports()
		}
		params[idx].PkgPath = i.imports[name]
	}
}
