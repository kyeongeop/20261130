# 检测规则编排平台：规则审批状态

本仓库实现规则版本从草稿到正式发布、撤回的完整状态机。实现仅使用 Go
1.24 标准库，规则模式用 `regexp` 校验，状态通过 `encoding/json` 持久化，
并借助 `os` 以原子替换方式写入文件。

## 状态与操作者

| 当前状态 | 允许操作 | 操作者角色 | 下一状态 |
| --- | --- | --- | --- |
| 草稿 `draft` | 创建/编辑/提交测试 | `editor` | 草稿或待测试 |
| 待测试 `pending_test` | 标记测试通过 | `tester` | 待审批 |
| 待审批 `pending_approval` | 审批通过 | `approver` | 灰度 |
| 灰度 `gray` | 发布 | `release_manager` | 正式 |
| 正式 `formal` | 撤回 | `release_manager` | 撤回 |
| 撤回 `withdrawn` | 创建新版本 | `editor` | 新版本草稿 |

灰度状态也可以由 `release_manager` 撤回。只有当前版本可以执行流程操作；
任何越权、跳步或过期版本操作都会返回可判定的错误。

## 版本不可变规则

- 每个规则包含连续编号的版本，`CurrentVersion` 始终指向最新版本。
- 草稿可以原地编辑，并追加一条编辑审计记录。
- 版本进入正式状态后，内容和既有审计历史不可修改。
- 正式或撤回版本的后续修改必须调用 `CreateVersion`，生成下一版本的草稿。
- 新版本的创建不会改变旧版本的内容、状态或历史。
- 所有状态流转保存在版本内的追加式 `Transitions` 中，包含操作者、角色、
  动作、原状态和新状态。

## 使用方式

```go
service, err := detectionrules.Open("./data/rules.json")
if err != nil {
    return err
}

editor := detectionrules.Actor{ID: "alice", Role: detectionrules.RoleEditor}
rule, err := service.CreateDraft(editor, detectionrules.RuleInput{
    Name:    "credential access",
    Pattern: `(?i)password\s*=`,
})
if err != nil {
    return err
}

rule, err = service.SubmitForTest(editor, rule.ID, rule.CurrentVersion)
```

后续依次调用：

- `PassTest(tester, ruleID, version)`
- `Approve(approver, ruleID, version)`
- `Publish(releaseManager, ruleID, version)`
- `Withdraw(releaseManager, ruleID, version)`
- `CreateVersion(editor, ruleID, publishedVersion, input)`

读取接口为 `GetRule` 和 `ListRules`。错误哨兵包括
`ErrForbidden`、`ErrInvalidState`、`ErrStaleVersion` 和
`ErrImmutableVersion`，可用 `errors.Is` 判断。

## 持久化

`FileStore` 将整个状态写为带格式的 JSON。保存时先写入同目录临时文件，
设置 `0600` 权限后再原子替换目标文件；不存在的状态文件按空状态处理。
也可以通过实现 `Store` 接口替换持久化实现。

## 验证

```sh
go test ./...
go build ./...
```

测试覆盖完整生命周期、每步角色限制、非法跳转、发布后版本冻结、撤回后新建
版本、JSON 重新加载和损坏文件拒绝。
