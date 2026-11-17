---
outline: deep
---

# 发布插件

插件打包为 `.tar.gz` 安装包，支持直接分发、发布到 npm、自建 catalog，或按上游流程提交到由 [kite-org/kite-plugins](https://github.com/kite-org/kite-plugins) 维护的官方目录，供包括 KubeOsprey 在内的下游发行版使用。

## 版本规则

- 版本号是**不带 `v` 前缀**的语义化版本（如 `0.1.3`）。
- **同一 ID + 版本对应不可变的包内容**。KubeOsprey 按内容 SHA-256 存储资产，任何内容变更——哪怕只改了一个字符串——都必须递增版本号，否则 KubeOsprey 拒绝安装。
- `engines.kite` 决定插件可安装的 KubeOsprey 版本范围。仅正式版本（`X.Y.Z` 或 `vX.Y.Z`）在安装和目录展示时校验该范围；开发、预发布等非正式构建跳过 KubeOsprey 版本匹配。所有构建仍会校验 SDK 兼容性。

## README

插件根目录的 `README.md` 会自动复制进 `dist/` 并包含在归档中。catalog 分发时，KubeOsprey 的插件目录可以在线预览这份 README。README 中指向未随包分发文件的链接请使用完整的仓库 URL。

## 发布到 npm

在插件项目的 `package.json` 中移除 `"private": true`，并声明构建产物：

```json
{
  "name": "my-plugin",
  "version": "0.1.0",
  "files": ["dist"],
  "keywords": ["kite-plugin"]
}
```

保留项目其余字段与脚本，构建并发布到公共 npm 源：

```sh
pnpm run build
npm login --registry=https://registry.npmjs.org
npm publish --access public --registry=https://registry.npmjs.org
```

发布包必须包含 `dist/plugin.json` 及其引用的全部资源；`plugin.json` 与资源直接放在 npm 包根目录也可以。npm 包版本必须与 `plugin.json` 的版本一致。KubeOsprey 只下载构建产物，不会执行 npm 脚本或安装依赖。

带 `kite-plugin` 关键字的包在 npm 收录后会出现在插件目录的社区结果中（排在目录条目之后，目录条目带勾选标记）。该关键字不是安全或兼容性认证。社区发现由浏览器直查 npmjs 并在本地过滤；安装与更新的下载仍在服务端执行。

在 **插件管理 → 从 npm 安装** 输入包名并选择 **npmjs** 或 **npmmirror**，KubeOsprey 会安装 `latest` 版本并自动启用。支持不带 scope 和带 scope（`@scope/my-plugin`）的包名；manifest 的插件 ID 仍须遵守 ID 规则。当前 SDK 从构建项目名推导 ID，因此发布带 scope 的包需要单独一个发布用 `package.json`（含 scope 名称与一致的版本）与构建产物并列。

更新时递增版本号、重新构建并发布。KubeOsprey 在打开「已安装插件」或点击刷新按钮时检查 npm 更新；点击「更新」安装展示的版本并保留启用状态。服务端从保存的 npmjs/npmmirror 下载 URL 识别包名与源。浏览器按各自的安装源独立检查更新；npmmirror 同步新发布版本可能有延迟。

发布选项详见 [npm publish](https://docs.npmjs.com/cli/v11/commands/npm-publish/)，镜像说明见 [npmmirror](https://npmmirror.com/)。

## 私有分发

### 直接安装

在 **插件管理 → 从文件安装** 上传 `.tar.gz`。适合内部使用和小范围共享。归档上限 50 MiB。

### 自建静态 catalog

为插件目录生成可托管的静态文件：

```sh
pnpm run catalog --base-url https://plugins.example.com/
```

产出：

```text
dist/catalog/
├── catalog.json          # 目录索引：元数据、版本、下载 URL、SHA-256
├── packages/             # 各插件归档
└── readmes/              # README 预览文件
```

把 `dist/catalog/` 上传到任意 HTTP(S) 静态主机，然后在 KubeOsprey **设置 → 通用 → 插件目录** 中填入 `catalog.json` 地址。归档与 catalog 分开托管时：

```sh
pnpm run catalog \
  --base-url https://plugins.example.com/ \
  --package-base-url https://downloads.example.com/plugins/
```

先上传 `packages/`，再发布 `catalog.json` 和 `readmes/`。

## 提交到上游官方目录

以下属于上游 Kite 插件生态的贡献流程：将开发完成的插件提交到 [kite-org/kite-plugins](https://github.com/kite-org/kite-plugins)，审核合并后发布到官方目录。不想走上游流程的团队，可继续使用上文的自建 catalog（`catalog.json` 格式不变）或直接分发安装包。

1. Fork 并 clone 仓库。
2. 将插件源码放入 `plugins/<插件 ID>/`，目录名与 `package.json` 中的 `name` 一致。附上介绍插件功能和使用方法的 `README.md`，不要提交 `dist/` 或安装包。
3. 在仓库根目录运行 `pnpm install`，将插件源码和更新后的 `pnpm-lock.yaml` 一起提交 PR。

PR 合并到 `main` 后，发布流程会自动构建尚未发布的插件版本并更新以下目录：

| 目录         | 地址                                                       |
| ------------ | ---------------------------------------------------------- |
| GitHub Pages | `https://kite-org.github.io/kite-plugins/catalog.json`     |
| EdgeOne      | `https://plugins.kitehq.dev/catalog.json`（KubeOsprey 默认目录） |
