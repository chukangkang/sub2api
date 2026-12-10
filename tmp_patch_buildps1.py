import io, sys

path = "/mnt/e/sd/sub2api/backend/scripts/build-linux.ps1"
with io.open(path, "r", encoding="utf-8") as f:   # universal newlines -> \n
    src = f.read()

pairs = [
    (
        "#   -Version 0.2.7              手动指定版本号（默认读 cmd/server/VERSION）\n"
        "#   -LicensePublicKey <key>     手动指定公钥（默认用内置值）\n"
        "#   -Out bin\\sub2api            输出路径\n",
        "#   -Version 0.2.7              手动指定版本号（默认读 cmd/server/VERSION）\n"
        "#   -Out bin\\sub2api            输出路径\n"
        "#\n"
        "# 授权已改为远程校验，不再需要编译期公钥；见 docs/REMOTE_LICENSE.md。\n",
    ),
    (
        'param(\n'
        '    [string]$Version = "",\n'
        '    [string]$LicensePublicKey = "qnmdBw9L6pEU7QLuiHvbDk-va7XOLDdljDjVGUOJr-M",\n'
        '    [string]$Out = "bin\\sub2api"\n'
        ')',
        'param(\n'
        '    [string]$Version = "",\n'
        '    [string]$Out = "bin\\sub2api"\n'
        ')',
    ),
    (
        '-X main.BuildType=release -X main.LicensePublicKey=$LicensePublicKey" `',
        '-X main.BuildType=release" `',
    ),
]

for old, new in pairs:
    if src.count(old) != 1:
        print("FAIL: %r (found %d)" % (old[:50], src.count(old)))
        sys.exit(1)
    src = src.replace(old, new, 1)

with io.open(path, "w", encoding="utf-8", newline="\r\n") as f:
    f.write(src)
print("OK")
