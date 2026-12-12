# Maintainer: pshell
pkgname='pshell-bin'
pkgver='0.5.13'
pkgrel=1
pkgdesc='SSH client with terminal, SFTP, port forwarding and an AI assistant'
arch=('aarch64')
license=('custom')
depends=('libxcb' 'cairo' 'fontconfig' 'pango' 'glib2')
optdepends=('libxcb-cursor: pointers that follow the desktop cursor theme and size; without it the pointer uses a fixed small glyph' 'vulkan-icd-loader: GPU acceleration; without it the application draws on the CPU')
provides=('pshell')
conflicts=('pshell')
options=('!strip' '!debug')

_archive='pshell-0.5.13-linux-arm64.tar.gz'
_exe='pshell'
_desktop='io.github.aimdotsh.pshell'
_icon_size=256

source=('pshell-0.5.13-linux-arm64.tar.gz::https://github.com/aimdotsh/pshell/releases/download/v0.5.13/pshell-0.5.13-linux-arm64.tar.gz')
sha256sums=('43a87a0e940c566fe7f81befb97cb97e42375298dfeece34bfc26d297684e8d4')

package() {
	install -dm755 "$pkgdir/opt/$pkgname"
	bsdtar -xf "$srcdir/$_archive" -C "$pkgdir/opt/$pkgname" --strip-components=1
	rm -f "$pkgdir/opt/$pkgname/install.sh"

	install -dm755 "$pkgdir/usr/bin"
	ln -s "/opt/$pkgname/$_exe" "$pkgdir/usr/bin/$_exe"

	install -Dm644 "$pkgdir/opt/$pkgname/$_exe.desktop" "$pkgdir/usr/share/applications/$_desktop.desktop"
	if [ "$_icon_size" -gt 0 ]; then
		install -Dm644 "$pkgdir/opt/$pkgname/$_exe.png" \
			"$pkgdir/usr/share/icons/hicolor/${_icon_size}x${_icon_size}/apps/$_exe.png"
	fi
	if [ -f "$pkgdir/opt/$pkgname/$_exe.mime.xml" ]; then
		install -Dm644 "$pkgdir/opt/$pkgname/$_exe.mime.xml" "$pkgdir/usr/share/mime/packages/$_desktop.xml"
	fi
	install -Dm644 "$pkgdir/opt/$pkgname/README.txt" "$pkgdir/usr/share/doc/$pkgname/README.txt"
}
