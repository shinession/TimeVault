# English

# 0023. A release is signed, and people's computers take no other program

## Status

Accepted for 1.5.1 (2026-12-20). Changes how the clients of [0021](./0021-clients-on-peoples-computers.md) update themselves; the servers update themselves as in [0014](./0014-self-update-from-a-release-manifest.md).

## Context

- The client on a person's computer runs with administrator rights and takes its new versions from its host. The hash of the program comes from the same host as the program, so whoever can change the traffic can change both.
- 1.4.0 and 1.5.0 therefore took a program over https only. The servers have no https, so no computer would ever have updated itself.

## Decision

- **A release carries an Ed25519 signature** over its version and the SHA-256 of the program. It is made with the release key, which stays with whoever releases; the public key is in the program (`releaseKeys` in `internal/update/sign.go`).
- **The signature is behind the end of the program file** (64 bytes and a mark), where Windows ignores it. It goes wherever the file goes: through the release folder, the automatic update of a server of an earlier version, or a copy by hand. No second file can be forgotten.
- **A computer takes a program only when** it is newer than its own and carries a valid signature of a known key for the version that the host names; over http and https alike. An older release, although signed, is not taken, so nobody can bring a fault back by offering an old program.
- `scripts\release.ps1` signs. Without the key it stops, unless `-Unsigned` says that the release is for servers only. A host whose program is not signed says so in its log and to its computers, whose window then says that the IT department installs the new version.

## Alternatives considered

- **https for the servers.** Worth having for the passwords and the content, and independent of this: it needs certificates that every computer trusts. A signature also protects against a host that somebody else controls.
- **An HMAC with a shared key**, as another program of the owner uses. The key would be on every computer, so any computer could sign.
- **Authenticode.** Needs a certificate that the computers trust. It would also say who made the program to Windows and to security software, which this signature does not; both can be used together (the signature of Windows goes on last).

## Consequences

- **Whoever has the release key can give a program with administrator rights to every computer.** The file is kept out of this repository. A lost or stolen key is replaced: add the new public key, release with the old key once, then take the old public key out.
- The check trusts the program that is there. The first copy on a computer has to come from a place that is trusted.
- The servers do not ask for the signature.

---

# 中文

# 0023. 发布版本带签名，人们的电脑不接受其他程序

## 状态

于 2026-12-20 在 1.5.1 中被接受。改变了 [0021](./0021-clients-on-peoples-computers.md) 中客户端更新自己的方式；服务器仍按 [0014](./0014-self-update-from-a-release-manifest.md) 更新自己。

## 背景

- 个人电脑上的客户端以管理员权限运行，并从它的主机获取新版本。程序的哈希和程序来自同一台主机，所以能改动流量的人可以同时改动两者。
- 因此 1.4.0 和 1.5.0 只通过 https 接受程序。而服务器没有 https，所以没有一台电脑会自动更新。

## 决定

- **发布版本带有 Ed25519 签名**，覆盖它的版本号和程序的 SHA-256。签名用发布密钥生成，密钥由负责发布的人保管；公钥写在程序里（`internal/update/sign.go` 中的 `releaseKeys`）。
- **签名附在程序文件的末尾之后**（64 字节加一个标记），Windows 会忽略它。文件到哪里，签名就到哪里：经过发布文件夹、早期版本服务器的自动更新，或者手工复制。不会有第二个文件被遗忘。
- **电脑只在以下条件都满足时接受程序：** 它比自己的版本新，并且带有已知密钥对主机所报版本的有效签名；http 和 https 都一样。较旧的发布版本即使有签名也不接受，所以没有人能靠提供旧程序把已修复的问题带回来。
- 签名由 `scripts\release.ps1` 完成。没有密钥时脚本会停止，除非用 `-Unsigned` 说明该发布只给服务器使用。程序没有签名的主机会在日志里说明，也会告诉它的电脑，电脑的窗口就会提示由 IT 部门安装新版本。

## 考虑过的其他方案

- **给服务器配 https。** 对密码和内容来说值得做，与本决定互不影响：它需要每台电脑都信任的证书。签名还能防范主机被他人控制的情况。
- **用共享密钥的 HMAC**，负责人的另一个程序就是这样做的。那样每台电脑上都有密钥，任何一台电脑都能签名。
- **Authenticode。** 需要电脑信任的证书。它还能向 Windows 和安全软件说明程序是谁制作的，这是本签名做不到的；两者可以同时使用（Windows 的签名最后加）。

## 影响

- **拥有发布密钥的人，可以把带管理员权限的程序交给每一台电脑。** 密钥文件不放在本仓库中。密钥丢失或被盗时要更换：加入新公钥，用旧密钥发布一次，再去掉旧公钥。
- 检查依赖已经在电脑上的程序。电脑上的第一份程序必须来自可信的地方。
- 服务器不检查签名。
