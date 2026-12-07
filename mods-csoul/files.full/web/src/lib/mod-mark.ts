// 二开功能标记（v0.4.70-mod.3）：所有二开新增的入口/字段统一用紫色，方便和
// 上游原版功能区分。集中在这里是为了「一改全改」——要换色或去掉标记只动这个文件。
//
// 注意：Tailwind 只识别静态字面量，所以这里必须是完整类名字符串，不能拼接。
export const MOD_TEXT = "text-violet-600 dark:text-violet-400";

// 小徽标「二开」：跟在字段名后面，提示这不是上游功能。
export const MOD_BADGE =
  "rounded bg-violet-500/15 px-1 py-0.5 align-middle text-[10px] font-medium text-violet-600 dark:text-violet-400";

// 紫色描边按钮（未选中态）：用于「合并到其他发现」这类二开动作。
export const MOD_BTN =
  "border-violet-500/40 text-violet-600 hover:bg-violet-500/10 hover:text-violet-700 dark:text-violet-400 dark:hover:text-violet-300";

// 紫色实心按钮（选中态）。
export const MOD_BTN_ACTIVE = "bg-violet-600 text-white hover:bg-violet-600/90";

export const MOD_HINT = "text-violet-600/80 dark:text-violet-400/80";
