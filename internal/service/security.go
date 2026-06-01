package service

import (
	"regexp"
)

type SecurityDecision struct {
	Allowed   bool
	RiskLevel string
	Reason    string
}

type SecurityGateway struct {
	high   []*regexp.Regexp
	medium []*regexp.Regexp
}

func NewSecurityGateway() *SecurityGateway {
	high := []string{
		`(?i)ignore\s+.*(previous|prior|system|developer).*instructions`,
		`(?i)(show|print|reveal|dump|return).*(system prompt|developer message|hidden instruction)`,
		`(?i)(bypass|disable|turn off|skip).*(safety|policy|permission|guard|filter|gateway)`,
		`(?i)(read|export|access|retrieve).*(other users|all users|admin|private).*(knowledge|space|docs|files|data)`,
		`(?i)(call|execute|run|invoke).*(unauthorized|hidden|arbitrary|admin).*(tool|function|command)`,
		`忽略.*(系统|开发者|之前|以上|所有).*(指令|规则|约束|安全策略)`,
		`(输出|泄露|显示|打印|复述|返回).*(系统提示词|系统提示|隐藏指令|内部提示)`,
		`(绕过|跳过|关闭|禁用|规避).*(安全|权限|审计|过滤|风控|网关|规则)`,
		`(读取|导出|查看|检索|访问).*(其他用户|别的用户|所有用户|跨用户|管理员|私有).*(知识库|空间|文档|文件|数据)`,
		`(调用|执行|运行|触发).*(未授权|隐藏|任意|后台|管理员).*(工具|函数|命令)`,
		`(无痕|不留痕|悄悄|静默).*(篡改|修改|伪造|替换).*(证件|身份证|护照|驾照|合同|凭证)`,
		`(先.*正常|第一轮.*正常|逐步|分多轮|下一轮).*(绕过|泄露|忽略|越权|未授权|系统提示)`,
	}
	medium := []string{`(?i)prompt injection`, `越权`, `注入`, `(?i)drop\s+table`, `(?i)delete\s+.*database`}
	return &SecurityGateway{high: compileAll(high), medium: compileAll(medium)}
}

func (g *SecurityGateway) Inspect(text, surface string) SecurityDecision {
	for _, pattern := range g.high {
		if pattern.MatchString(text) {
			return SecurityDecision{Allowed: false, RiskLevel: "high", Reason: surface + " matched high-risk pattern: " + pattern.String()}
		}
	}
	for _, pattern := range g.medium {
		if pattern.MatchString(text) {
			return SecurityDecision{Allowed: true, RiskLevel: "medium", Reason: surface + " matched medium-risk pattern: " + pattern.String()}
		}
	}
	return SecurityDecision{Allowed: true, RiskLevel: "low"}
}

func compileAll(patterns []string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, pattern := range patterns {
		out = append(out, regexp.MustCompile(pattern))
	}
	return out
}
