# 依赖和资源说明

RICHME 的独立实现与本仓库自行绘制的 SVG 图标采用根目录的 MIT License。第三方依赖各自保留原有许可证，不因本项目的许可而改变。

Go 依赖及精确版本见 `server-go/go.mod` 与 `server-go/go.sum`，前端测试依赖见 `package.json` 与 `package-lock.json`。已有依赖的许可文本保存在 `docs/licenses/`；依赖未作为源码打包到本仓库。

Android Gradle Wrapper 来自 Gradle，遵循 Apache License 2.0；其许可文本保存在 `docs/licenses/gradle.txt`。Android 工程是复用同一个 H5 页面的 WebView 外壳。

`web/assets/pixiu/` 的目录名及图标 ID 用于保持历史导入字段的兼容性。其中的公开版图片均为 RICHME 重新绘制的 SVG，并非从其他应用提取的图片。机构名称只是标识，不表示本项目与相关银行、支付平台、证券公司或其他机构存在授权、合作或关联。

`server-go/internal/pixiucore/schema.json` 保存兼容旧账本格式所需的结构元数据和内置字典，不包含用户账目。内置分类的原同步标记、修改时间和备注已清空。原应用安装包、解密密钥、用户资料及私有迁移桥接不随项目分发。

可选的 `tools/export_pixiu.py` 需要用户自行提供兼容的本机只读桥接；RICHME 的启动、记账和 Docker 部署不依赖该工具。导出的文件包含私人数据，应自行保存，不能提交到公开仓库。
