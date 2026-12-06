# 账户图标

公开版包含自行绘制的 SVG 账户文字标识与类型图标，保存在 `web/assets/pixiu/`。沿用的目录名称和 ID 用于兼容已有账本的 `AccountIcon` 字段；图片本身不包含原应用资源。

`icons.json` 保存标识、机构名称、分组、相对 URL 和 SHA256。银行名称使用首字、常见缩写或文字区分，类型图标使用通用卡片图形。这些标识并非银行官方 logo。

图片由本站静态提供，没有外部字体、远程图片追踪或第三方图标 CDN。未识别的自定义图标保留原记录，并使用默认账户图形显示。

## 在自部署中保留自己的图标

分离前后端的 Compose 配置 `deploy/compose.crawler.yaml` 支持独立图标目录。在部署目录的 `.env` 中设置：

```dotenv
RICHME_ACCOUNT_ICONS_DIR=./branding/account-icons
```

该目录包含 `icons.json`、`account-icons/` 和 `account-types/`，结构与 `web/assets/pixiu/` 一致。目录须可被两个容器读取；Compose 将其分别以只读方式挂载到前端和后端的静态资源路径。未设置变量时，使用当前发行版本自带的图标。

替换资源时保留已有 `icons.json` 条目的 ID、名称和分组，沿用账本中保存的 `AccountIcon`。条目 URL 使用 `/assets/pixiu/account-icons/文件名.png`（也支持 JPG、JPEG、SVG），类型图标由 `type_icons` 指定；对应文件应放在上述目录中。替换时同步更新 `extension` 和 SHA256。

后续升级保留该目录及 `.env` 中的配置，再按原部署命令更新容器。独立目录优先于镜像中自带的图标，因此不会因更换发行版本被替换。浏览器刷新后重新获取图标目录和资源。自行提供的资源包由部署者管理，不包含在公共源码中。
