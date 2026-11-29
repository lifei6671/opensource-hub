# 管理后台界面规范

用于管理员日常收录、编辑、审核和运营。保持现有绿色品牌、中文系统字体及原有任务流程；优先让列表可扫描、表单易检查、关键操作易找到。

- 采用 Carbon 紧凑表单的 32px 桌面控件基线、4px 间距网格；触控设备及窄屏恢复至少44px操作高度。常规文字14px，标签与次要信息12px，页面标题和核心数值20px；触屏输入使用16px避免iOS自动缩放，最多四种字号。
- 参考 Linear 的中性表面层级、克制的细线分隔和中等字重，映射到项目 Radix Gray/Sand/Green，不引入新字体或品牌颜色。背景与侧栏2阶、内容表面1阶、交互背景3–5阶、边框6–8阶、操作强调及正文11–12阶；危险和警告分别用Red与Amber。
- 桌面导航208px；主区24px边距；编辑器主区与272px属性栏间隔24px。表单字段间隔16px，区块间隔24px；重复列表紧凑显示，说明单行截断，完整内容在编辑页查看。
- 输入框和按钮6px圆角、功能容器8px圆角、0.5px边框；无装饰阴影、渐变或卡片左侧色条。焦点环清晰可见，状态不能只靠颜色。
- 编辑页标题和保存操作随滚动保留；分类、标签、平台位于同一属性栏。图片库默认折叠，已选图片始终可见。按钮具有hover、active、focus、disabled、busy状态，不添加位移动画。
- 800px及以下使用单列、横向可滚动导航和完整触控目标。保留表格自身的水平滚动，禁止页面溢出；320px、390px、768px及桌面分别验收浅色和深色。
- 功能、字段、认证、自动建议、revision、审核发布和危险操作确认沿用原有契约。不要通过压小文字、隐藏表单标签或削弱触屏目标换取紧凑感。

规范参考：[Carbon Text input](https://www.carbondesignsystem.com/building-blocks/core/components/text-input/guidelines)、[Radix Colors](https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale)。
