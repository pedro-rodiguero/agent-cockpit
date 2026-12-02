# Signs Agent Cockpit.app and the cockpit binary with a certificate of this Mac's own, so macOS remembers the permissions given
# to the app between builds. An ad-hoc signature names the build's hash, so every build is a new app to
# macOS and each permission is asked again; a certificate's signature names the certificate instead.
#
# The certificate is self-signed and kept, with its key, in a keychain of its own whose password lives
# next to it: making and using it asks nothing, and the login keychain is not touched. It only signs
# this app on this Mac. Sourced by install.sh; remove_signing undoes it.
#
#   sign_app <path> [identifier]   signs with the local certificate, made the first time; ad hoc if that fails.
#                                  A bare binary needs the identifier: codesign would otherwise use its file name.

SIGN_NAME="Agent Cockpit Local Signing"
SIGN_KEYCHAIN="$HOME/Library/Keychains/agent-cockpit-signing.keychain-db"
SIGN_PASSFILE="$HOME/Library/Application Support/agent-cockpit/signing-keychain-password"

signing_identity() {
	security find-identity -p codesigning "$SIGN_KEYCHAIN" 2>/dev/null | awk -v n="\"$SIGN_NAME\"" 'index($0, n) { print $2; exit }'
}

# make_signing_identity creates the keychain and the certificate in it. /usr/bin/openssl (LibreSSL) on
# purpose: OpenSSL 3 and later write a PKCS#12 that `security import` cannot read.
make_signing_identity() {
	local tmp pw
	tmp="$(mktemp -d)"
	mkdir -p "$(dirname "$SIGN_PASSFILE")"
	(umask 077 && /usr/bin/openssl rand -hex 24 >"$SIGN_PASSFILE")
	pw="$(cat "$SIGN_PASSFILE")"
	cat >"$tmp/cert.cnf" <<-EOF
	[req]
	distinguished_name = dn
	prompt = no
	x509_extensions = ext
	[dn]
	CN = $SIGN_NAME
	[ext]
	basicConstraints = critical,CA:false
	keyUsage = critical,digitalSignature
	extendedKeyUsage = critical,codeSigning
	EOF
	/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 7300 -config "$tmp/cert.cnf" \
		-keyout "$tmp/key.pem" -out "$tmp/cert.pem" 2>/dev/null &&
		/usr/bin/openssl pkcs12 -export -inkey "$tmp/key.pem" -in "$tmp/cert.pem" -name "$SIGN_NAME" \
			-out "$tmp/id.p12" -passout "pass:$pw" &&
		security delete-keychain "$SIGN_KEYCHAIN" 2>/dev/null
	security create-keychain -p "$pw" "$SIGN_KEYCHAIN" &&
		security set-keychain-settings "$SIGN_KEYCHAIN" &&
		security unlock-keychain -p "$pw" "$SIGN_KEYCHAIN" &&
		security import "$tmp/id.p12" -k "$SIGN_KEYCHAIN" -P "$pw" -T /usr/bin/codesign >/dev/null &&
		security set-key-partition-list -S apple-tool:,apple: -s -k "$pw" "$SIGN_KEYCHAIN" >/dev/null
	local status=$?
	rm -rf "$tmp"
	return $status
}

# sign_with_identity signs $1 with the certificate whose hash is $2. codesign finds an identity only in
# the keychains of the search list, so the signing keychain joins it for the moment of signing.
sign_with_identity() {
	local app="$1" hash="$2" ident="${3:-}" status list=()
	while IFS= read -r k; do
		k="${k#"${k%%[![:space:]]*}"}"; k="${k#\"}"; k="${k%\"}"
		[ -n "$k" ] && list+=("$k")
	done < <(security list-keychains -d user)
	security unlock-keychain -p "$(cat "$SIGN_PASSFILE")" "$SIGN_KEYCHAIN" || return 1
	security list-keychains -d user -s "${list[@]}" "$SIGN_KEYCHAIN"
	codesign --force --sign "$hash" ${ident:+--identifier "$ident"} "$app" >/dev/null 2>&1
	status=$?
	security list-keychains -d user -s "${list[@]}"
	return $status
}

sign_app() {
	local app="$1" ident="${2:-}" hash
	hash="$(signing_identity)"
	if [ -z "$hash" ] || [ ! -f "$SIGN_PASSFILE" ]; then
		echo "→ creating a local signing certificate, so macOS keeps the app's permissions between builds"
		make_signing_identity && hash="$(signing_identity)"
	fi
	if [ -n "$hash" ] && sign_with_identity "$app" "$hash" "$ident"; then
		return 0
	fi
	echo "! could not sign with the local certificate: signing ad hoc, and macOS will ask for the app's permissions again" >&2
	codesign --force --sign - ${ident:+--identifier "$ident"} "$app" >/dev/null
}

remove_signing() {
	security delete-keychain "$SIGN_KEYCHAIN" 2>/dev/null || true
	rm -f "$SIGN_PASSFILE"
}
