package model

// 本文件守卫 P4 F10 的时间单位口径。
//
// # 它防的是什么（工程实测撞出来的，不是理论风险）
//
// `ExecutionJob` 同一张表里存在**两种时间单位**：
//
//	CreatedAt / UpdatedAt   int64 `gorm:"autoCreateTime"`  ⇒ **秒**
//	                          （gorm/schema/field.go：无 milli/nano tag 时落 UnixSecond）
//	IsolationSince / IsolationReleasedAt                    ⇒ **毫秒**（跟随项目内 nowMillis 口径）
//
// 混用的后果不是「差 1000 倍」这么温和。F10 的门禁要做
// 「`isolation_since` 是否早于 `now - 超时`」的比较：
//
//	正确：since(1.79e12 ms) 与 now-24h(1.79e12 ms) 同量级 ⇒ 能正确判过期
//	写错：把下界写成 time.Now().Add(-24h).Unix()(1.79e9 秒)
//	      ⇒ since(1.79e12) > 下界(1.79e9) **恒成立**
//	      ⇒ 永远判「未过期」⇒ 自动解除永不生效
//
// 而「自动解除永不生效」正是 F10 要修的那个病 —— 修完看起来一切正常，
// 只是超时从来不起作用。这类缺陷没有任何报错，只能靠机检。
//
// # 为什么机检而不是只写注释
//
// model 字段上的 `★` 警告只在**读到那一行**时起作用，而误用发生在
// 写比较逻辑的人身上（他在 worker / controlplane 包里，不会翻这里）。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestIsolationTimestampsAreMilliseconds 断言四列的时间单位口径。
//
// 判据（三条，缺一条都可能让口径退化）：
//
//	① 两个时刻列的类型是 int64（不是 time.Time —— 那会让 gorm 自己决定单位）
//	② 字段文档标注了「Unix 毫秒」
//	③ 置位处用的构造器是 UnixMilli，不是 Unix
func TestIsolationTimestampsAreMilliseconds(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "execution_job.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("解析 execution_job.go 失败: %v", err)
	}

	wantMillis := map[string]bool{"IsolationSince": false, "IsolationReleasedAt": false}
	// 文档里必须出现「毫秒」的字段（IsolationSince 与 IsolationReleasedAt 同属一组）。
	docMentionsMilli := false

	ast.Inspect(f, func(n ast.Node) bool {
		gd, ok := n.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			return true
		}
		if gd.Doc != nil && strings.Contains(gd.Doc.Text(), "毫秒") {
			docMentionsMilli = true
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "ExecutionJob" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, fld := range st.Fields.List {
				if fld.Doc != nil && strings.Contains(fld.Doc.Text(), "毫秒") {
					docMentionsMilli = true
				}
				for _, name := range fld.Names {
					if _, tracked := wantMillis[name.Name]; !tracked {
						continue
					}
					// ① 必须是 int64
					id, isIdent := fld.Type.(*ast.Ident)
					if !isIdent || id.Name != "int64" {
						t.Fatalf("%s 的类型不是 int64（实际 %T）——\n"+
							"用 time.Time 会让 gorm 按它自己的规则选单位，"+
							"而本表其余时刻列已经是秒，混用后门禁比较恒成立", name.Name, fld.Type)
					}
					wantMillis[name.Name] = true
				}
			}
		}
		return true
	})

	for name, found := range wantMillis {
		if !found {
			t.Fatalf("没找到字段 %s（改名了？本守卫需要同步）—— "+
				"它是 F10 隔离时效判定的唯一时间依据", name)
		}
	}
	// ② 文档必须写明单位。只标"时间"不够：读者仍要猜是秒还是毫秒。
	if !docMentionsMilli {
		t.Fatal("ExecutionJob 的字段文档里没有「毫秒」字样 —— " +
			"同一张表的 CreatedAt/UpdatedAt 是秒，不写明单位读者必然混用")
	}
}

// TestStampIsolationUsesUnixMilli 断言置位路径用的是毫秒构造器。
//
// 这条与上一条分工不同：上一条守「字段声明」，这一条守「实际写入的值」。
// 字段声明对、写入时用了 Unix() 同样会得到一个差 1000 倍的值。
func TestStampIsolationUsesUnixMilli(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "../store/execution_job_repository.go", nil, 0)
	if err != nil {
		t.Fatalf("解析 execution_job_repository.go 失败: %v", err)
	}

	found := false
	var badCalls []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// 只看 time.Now().Unix*() 形态
		inner, ok := sel.X.(*ast.CallExpr)
		if !ok {
			return true
		}
		innerSel, ok := inner.Fun.(*ast.SelectorExpr)
		if !ok || innerSel.Sel.Name != "Now" {
			return true
		}
		switch sel.Sel.Name {
		case "UnixMilli":
			found = true
		case "Unix", "UnixNano":
			badCalls = append(badCalls, sel.Sel.Name)
		}
		return true
	})

	for _, bad := range badCalls {
		t.Fatalf("execution_job_repository.go 里用了 time.Now().%s()。\n"+
			"本文件写入的隔离时刻是**毫秒**口径（同 nowMillis），用 %s 会差 1000 倍：\n"+
			"门禁比较 `since > now-超时` 会恒成立 ⇒ 自动解除永不生效（F10 要修的病原地复发）。",
			bad, bad)
	}
	if !found {
		t.Fatal("execution_job_repository.go 里找不到 time.Now().UnixMilli() —— " +
			"隔离起算时刻的写入路径失踪了（改名？），本守卫会变成空转")
	}
}
