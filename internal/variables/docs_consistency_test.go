package variables_test

import (
	"strings"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/builder"
	"github.com/LiteyukiStudio/devops/internal/variables"
)

// 构建执行器在检出代码后重新渲染镜像 Tag 与 Build Args；它必须识别 Go 侧定义的每个变量。
func TestBuildTemplateVariablesAreRenderedByExecutor(t *testing.T) {
	script := builder.ExecutorScript()
	for _, name := range variables.BuildTemplateVariables() {
		if !strings.Contains(script, "replace_token '"+name+"'") {
			t.Errorf("builder executor does not render build template variable %s", name)
		}
	}
}
