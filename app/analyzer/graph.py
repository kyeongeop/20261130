from __future__ import annotations

import ast
from dataclasses import dataclass, field
from pathlib import Path

from .models import CallEdge, CallNode, EdgeKind, QualifiedName

SKIP_DIRS = {".venv", "venv", "__pycache__", ".git", "node_modules", "tests"}


class _Scope(ast.NodeVisitor):
    """收集单个模块内的函数定义、导入绑定与调用边。"""

    def __init__(
        self,
        module: str,
        project_modules: set[str],
        project_functions: set[str] | None = None,
    ):
        self.module = module
        self.project_modules = project_modules
        self.project_functions = project_functions or set()
        self.nodes: dict[str, CallNode] = {}
        self.edges: list[CallEdge] = []
        self.imports: dict[str, str] = {}
        self.local_modules: dict[str, str] = {}
        self.local_functions: dict[str, str] = {}
        self.classes: dict[str, str] = {}
        self.main_guard_funcs: set[str] = set()
        self._class_stack: list[str] = []
        self._func_stack: list[str] = []
        self._local_vars: dict[str, str] = {}
        self.current_file = ""

    def visit_Import(self, node: ast.Import) -> None:
        for alias in node.names:
            bound = alias.asname or alias.name.split(".")[0]
            self.imports[bound] = alias.name
            top_package = alias.name.split(".")[0]
            if self._is_local_module(top_package):
                self.local_modules[bound] = alias.name

    def visit_ImportFrom(self, node: ast.ImportFrom) -> None:
        module = self._resolve_relative(node.module or "", node.level)
        for alias in node.names:
            bound = alias.asname or alias.name
            target = f"{module}.{alias.name}" if module else alias.name
            self.imports[bound] = target
            if module and self._is_local_module(module):
                self.local_modules[bound] = target
                if target in self.project_functions:
                    self.local_functions[bound] = target

    def _is_local_module(self, module: str) -> bool:
        if module in self.project_modules:
            return True
        return any(
            known.startswith(f"{module}.") for known in self.project_modules
        )

    def _resolve_relative(self, module: str, level: int) -> str:
        if level == 0:
            return module
        parts = self.module.split(".")
        keep = len(parts) - level + (0 if module else 1)
        base = parts[: max(keep, 1)]
        return ".".join([*base, module]) if module else ".".join(base)

    def visit_ClassDef(self, node: ast.ClassDef) -> None:
        self.classes[node.name] = f"{self.module}.{node.name}"
        self._class_stack.append(node.name)
        self.generic_visit(node)
        self._class_stack.pop()

    def _function_qname(self, node: ast.FunctionDef | ast.AsyncFunctionDef) -> QualifiedName:
        if self._class_stack:
            func = ".".join([*self._class_stack, node.name])
        else:
            func = node.name
        return QualifiedName(module=self.module, func=func)

    def visit_FunctionDef(self, node: ast.FunctionDef) -> None:
        self._register_function(node)

    def visit_AsyncFunctionDef(self, node: ast.AsyncFunctionDef) -> None:
        self._register_function(node)

    def _register_function(self, node: ast.FunctionDef | ast.AsyncFunctionDef) -> None:
        qname = self._function_qname(node)
        self.nodes[qname.full] = CallNode(
            qname=qname, file=self.current_file, lineno=node.lineno
        )
        self._func_stack.append(qname.full)
        saved_vars = dict(self._local_vars)
        self._local_vars = {}
        self.generic_visit(node)
        self._func_stack.pop()
        self._local_vars = saved_vars

    def visit_Assign(self, node: ast.Assign) -> None:
        if (
            len(node.targets) == 1
            and isinstance(node.targets[0], ast.Name)
            and isinstance(node.value, ast.Call)
            and isinstance(node.value.func, ast.Name)
        ):
            class_name = node.value.func.id
            if class_name in self.classes:
                self._local_vars[node.targets[0].id] = self.classes[class_name]
        self.generic_visit(node)

    def visit_Call(self, node: ast.Call) -> None:
        caller = self._func_stack[-1] if self._func_stack else None
        if caller is not None:
            callee, kind = self._resolve_callee(node.func)
            self.edges.append(
                CallEdge(
                    caller=caller,
                    callee=callee,
                    kind=kind,
                    file=self.current_file,
                    lineno=node.lineno,
                )
            )
        self.generic_visit(node)

    def visit_If(self, node: ast.If) -> None:
        if _is_main_guard(node.test):
            for sub in ast.walk(node):
                if isinstance(sub, ast.Call):
                    name = _call_root_name(sub.func)
                    if name:
                        self.main_guard_funcs.add(f"{self.module}.{name}")
        self.generic_visit(node)

    def _resolve_callee(self, func: ast.expr) -> tuple[str, EdgeKind]:
        if isinstance(func, ast.Name):
            return self._resolve_name(func.id)
        if isinstance(func, ast.Attribute):
            chain = _attribute_chain(func)
            if chain:
                root, *attrs = chain
                if root in self._local_vars:
                    target = f"{self._local_vars[root]}.{'.'.join(attrs)}"
                    return target, EdgeKind.INTERNAL
                if root == "self" and self._class_stack:
                    target = f"{self.module}.{'.'.join(self._class_stack)}.{'.'.join(attrs)}"
                    return target, EdgeKind.INTERNAL
                if root in self.local_modules:
                    return f"{self.local_modules[root]}.{'.'.join(attrs)}", EdgeKind.INTERNAL
                if root in self.local_functions:
                    target = f"{self.local_functions[root]}.{'.'.join(attrs)}"
                    return target, EdgeKind.INTERNAL
                if root in self.imports:
                    return f"{self.imports[root]}.{'.'.join(attrs)}", EdgeKind.EXTERNAL
                local = f"{self.module}.{root}"
                if local in self.nodes or root in self.classes:
                    return f"{local}.{'.'.join(attrs)}", EdgeKind.INTERNAL
                return ".".join(chain), EdgeKind.UNRESOLVED
        return "<dynamic>", EdgeKind.UNRESOLVED

    def _resolve_name(self, name: str) -> tuple[str, EdgeKind]:
        if name in self.local_functions:
            return self.local_functions[name], EdgeKind.INTERNAL
        if name in self.local_modules:
            return self.local_modules[name], EdgeKind.INTERNAL
        if name in self.imports:
            return self.imports[name], EdgeKind.EXTERNAL
        local = f"{self.module}.{name}"
        if local in self.nodes:
            return local, EdgeKind.INTERNAL
        return name, EdgeKind.UNRESOLVED


ROUTE_DECORATORS = {"get", "post", "put", "patch", "delete", "api_route", "websocket"}


def _attribute_chain(node: ast.expr) -> list[str] | None:
    parts: list[str] = []
    while isinstance(node, ast.Attribute):
        parts.append(node.attr)
        node = node.value
    if isinstance(node, ast.Name):
        parts.append(node.id)
        return list(reversed(parts))
    return None


def _call_root_name(node: ast.expr) -> str | None:
    if isinstance(node, ast.Name):
        return node.id
    if isinstance(node, ast.Attribute):
        return _call_root_name(node.value)
    return None


def _is_main_guard(test: ast.expr) -> bool:
    if not isinstance(test, ast.Compare) or len(test.comparators) != 1:
        return False
    values = []
    for expr in (test.left, *test.comparators):
        if isinstance(expr, ast.Name):
            values.append(expr.id)
        elif isinstance(expr, ast.Constant):
            values.append(expr.value)
    return "__name__" in values and "__main__" in values


def _decorator_name(decorator: ast.expr) -> str | None:
    if isinstance(decorator, ast.Call):
        decorator = decorator.func
    if isinstance(decorator, ast.Attribute):
        return decorator.attr
    if isinstance(decorator, ast.Name):
        return decorator.id
    return None


def _find_route_entries(tree: ast.AST) -> dict[str, str]:
    entries: dict[str, str] = {}
    for node in ast.walk(tree):
        if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            continue
        for decorator in node.decorator_list:
            name = _decorator_name(decorator)
            if name in ROUTE_DECORATORS:
                entries[node.name] = f"fastapi route @{name}"
    return entries


@dataclass
class CallGraph:
    nodes: dict[str, CallNode] = field(default_factory=dict)
    edges: list[CallEdge] = field(default_factory=list)

    def outgoing(self, qname: str) -> list[CallEdge]:
        return [edge for edge in self.edges if edge.caller == qname]


def _module_name(path: Path, root: Path) -> str:
    relative = path.relative_to(root).with_suffix("")
    parts = [part for part in relative.parts if part != "__init__"]
    return ".".join(parts)


def _iter_python_files(root: Path) -> list[Path]:
    files: list[Path] = []
    for path in sorted(root.rglob("*.py")):
        if any(part in SKIP_DIRS for part in path.relative_to(root).parts):
            continue
        files.append(path)
    return files


def build_call_graph(source_root: str | Path) -> CallGraph:
    """静态扫描源码目录，构建项目内函数调用图并标记入口。"""

    root = Path(source_root).resolve()
    files = _iter_python_files(root)
    project_modules = {_module_name(path, root) for path in files}
    project_functions: set[str] = set()
    for path in files:
        tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
        probe = _Scope(_module_name(path, root), project_modules)
        probe.visit(tree)
        project_functions.update(probe.nodes)
    graph = CallGraph()
    for path in files:
        tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
        scope = _Scope(
            module=_module_name(path, root),
            project_modules=project_modules,
            project_functions=project_functions,
        )
        scope.current_file = str(path.relative_to(root))
        scope.visit(tree)
        graph.nodes.update(scope.nodes)
        graph.edges.extend(scope.edges)

        routes = _find_route_entries(tree)
        for func_name, reason in routes.items():
            qname = f"{scope.module}.{func_name}"
            node = graph.nodes.get(qname)
            if node and not node.is_entry:
                node.is_entry = True
                node.entry_reasons.append(reason)
        for func_name in scope.main_guard_funcs:
            node = graph.nodes.get(func_name)
            if node and not node.is_entry:
                node.is_entry = True
                node.entry_reasons.append("__main__ guard")
    return graph
