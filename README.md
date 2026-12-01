# bootchain — 固件启动链可视化

从固件镜像中的 `init`、`rc` 脚本和自定义配置重建设备启动链，显示启动
顺序、执行条件和最终服务程序；被注释掉或条件不满足的节点单独列出。
面向固件清点与发布系统的现场排查场景。

## 构建

依赖：C++20 编译器、CMake ≥ 3.20、系统 `libarchive` 运行库
（`libarchive.so`，无开发头文件时自动回退到 `third_party/libarchive_min.h`
中的最小声明）。除此之外只使用 C++ 标准库（含 `std::filesystem`）。

```sh
cmake -S . -B build
cmake --build build
ctest --test-dir build --output-on-failure
```

## 使用

```sh
bootchain <rootfs目录|镜像归档> [--format text|dot|json] [--runlevel N]
```

- 输入可以是解包后的 rootfs 目录，也可以是 `tar`/`tar.gz`/`cpio` 等
  libarchive 支持的镜像归档（只读加载，不解包到磁盘）。
- `--format text`（默认）打印编号启动链与“排除节点”清单；
  `--format dot` 输出 Graphviz 图（绿色=执行，灰色=被注释，
  黄色=条件不满足，红色=目标缺失）；`--format json` 供清点系统消费。
- `--runlevel N` 指定运行级（默认 3），用于展开 `rcN.d` 链接目录。

## 启动链来源

1. `/etc/inittab`：按 `sysinit → boot/bootwait → wait → once →
   respawn/askfirst` 排序；被注释的条目进入排除清单。
2. 自定义配置：`/etc/bootchain.conf`、`/etc/bootchain.d/*.conf`、
   `/etc/default/*`、`/etc/sysconfig/*` 中的 `KEY=value` 构成变量表，
   用于求值 rc 脚本中的条件；被注释的设置同样列入排除清单。
3. inittab 引用的 rc 脚本：静态扫描赋值、`. /etc/...` 引入、
   `[ ... ] && cmd` 与 `if ... fi` 条件、`for i in /etc/rc*.d/S??*` 循环，
   以及服务脚本最终 `exec`/`start-stop-daemon -x` 启动的守护程序。
4. 运行级链接目录 `/etc/rcN.d`、`/etc/rc.d/rcN.d`、`/etc/init.d/rcN.d`
   中的 `S##name` 链接按序号展开；`ENABLE_<NAME>=no` 的服务标记为
   条件不满足，悬空链接标记为目标缺失。

## 排除节点分类

- `disabled(commented)`：配置或命令在源文件中被注释。
- `condition-unmet`：守卫条件（`[ ... ]`、`ENABLE_*` 开关）求值为假。
- `missing-target`：引用的脚本或程序在镜像中不存在。

测试夹具见 `tests/fixture_rootfs`（含各类被注释、条件不满足和悬空
链接的示例）。
