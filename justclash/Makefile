include $(TOPDIR)/rules.mk

PKG_NAME:=justclash
PKG_VERSION:=1.0.0_rc2
PKG_RELEASE:=1

PKG_BUILD_DIR := $(BUILD_DIR)/$(PKG_NAME)
GO_MODULE_PATH := github.com/SaltyMonkey/justclash-go/src
GO_LDFLAGS := -s -w -X $(GO_MODULE_PATH)/app/constants.Version=$(PKG_VERSION)
ETC_FILES := default.config rulesets.json block.rulesets.json user.rulesets.json user.block.rulesets.json user_agents.json doh.json

PKG_MAINTAINER:=SaltyMonkey <https://github.com/SaltyMonkey>
PKG_LICENSE:=GPL-2.0-or-later

include $(INCLUDE_DIR)/package.mk

# Prebuilt static Go binaries are packaged for all OpenWrt targets without foreign-arch stripping.
RSTRIP:=:
STRIP:=:

define Package/$(PKG_NAME)
	SECTION:=net
	CATEGORY:=Network
	TITLE:=$(PKG_NAME)
	PKGARCH:=all
	DEPENDS:=+ubox +rpcd +curl +nftables +kmod-nft-tproxy +kmod-nf-tproxy +kmod-nft-nat +kmod-nft-fib +ca-bundle +zoneinfo-all
	CONFLICTS:=banip mihomo forkop luci-app-forkop podkop podkop-exp luci-app-podkop-exp sing-box sing-box-tiny luci-app-passwall luci-app-passwall2 dns-failsafe-proxy netshift luci-app-netshift nikki luci-app-nikki luci-app-ssclash tachyon luci-app-tachyon
endef

define Package/$(PKG_NAME)/description
	Transparent proxy solution for OpenWrt based on mihomo clash core.
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
endef

define Build/Configure
endef

# Map OpenWrt ARCH to Go target variables when compiling from ../src.
JC_GOARM :=
JC_GOMIPS :=
JC_GOMIPS64 :=
JC_CPU_TYPE := $(strip $(subst ",,$(CONFIG_CPU_TYPE)))
ifeq ($(ARCH),x86_64)
  JC_GOARCH:=amd64
else ifeq ($(ARCH),aarch64)
  JC_GOARCH:=arm64
else ifeq ($(ARCH),i386)
  JC_GOARCH:=386
else ifeq ($(ARCH),mips)
  JC_GOARCH:=mips
  JC_GOMIPS:=$(if $(filter y,$(CONFIG_SOFT_FLOAT)),softfloat,hardfloat)
else ifeq ($(ARCH),mipsel)
  JC_GOARCH:=mipsle
  JC_GOMIPS:=$(if $(filter y,$(CONFIG_SOFT_FLOAT)),softfloat,hardfloat)
else ifeq ($(ARCH),mips64)
  JC_GOARCH:=mips64
  JC_GOMIPS64:=$(if $(filter y,$(CONFIG_SOFT_FLOAT)),softfloat,hardfloat)
else ifeq ($(ARCH),mips64el)
  JC_GOARCH:=mips64le
  JC_GOMIPS64:=$(if $(filter y,$(CONFIG_SOFT_FLOAT)),softfloat,hardfloat)
else ifeq ($(ARCH),riscv64)
  JC_GOARCH:=riscv64
else ifeq ($(ARCH),loongarch64)
  JC_GOARCH:=loong64
else ifeq ($(ARCH),powerpc64le)
  JC_GOARCH:=ppc64le
else ifeq ($(ARCH),s390x)
  JC_GOARCH:=s390x
else ifeq ($(ARCH),arm)
  JC_GOARCH:=arm
  ifneq ($(findstring neon-vfp,$(JC_CPU_TYPE)),)
    JC_GOARM:=7
  else ifneq ($(findstring vfp,$(JC_CPU_TYPE)),)
    JC_GOARM:=6
  else ifneq ($(findstring neon,$(JC_CPU_TYPE)),)
    JC_GOARM:=6
  else
    JC_GOARM:=5
  endif
endif

define Build/Compile
	if [ -f ./files/usr/bin/justclash ]; then \
		cp ./files/usr/bin/justclash $(PKG_BUILD_DIR)/justclash; \
	else \
		if [ -z "$(JC_GOARCH)" ]; then \
			echo "Unsupported ARCH for building justclash from source: $(ARCH)" >&2; \
			exit 1; \
		fi; \
		CGO_ENABLED=0 GOOS=linux GOARCH="$(JC_GOARCH)" \
			GOARM="$(JC_GOARM)" GOMIPS="$(JC_GOMIPS)" GOMIPS64="$(JC_GOMIPS64)" \
			go -C ../src build -trimpath -gcflags="all=-l" -ldflags="$(GO_LDFLAGS)" \
			-o $(PKG_BUILD_DIR)/justclash .; \
	fi
endef

define Package/$(PKG_NAME)/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/justclash $(1)/usr/bin/justclash

	$(INSTALL_DIR) $(1)/usr/libexec/rpcd
	$(INSTALL_BIN) ./files/usr/libexec/rpcd/justclash $(1)/usr/libexec/rpcd/justclash
	sed -i -e 's|__COMPILED_VERSION_VARIABLE__|$(PKG_VERSION)|g' $(1)/usr/libexec/rpcd/justclash

	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/etc/config/justclash $(1)/etc/config/

	$(INSTALL_DIR) $(1)/etc/justclash
	$(INSTALL_CONF) $(addprefix ./files/etc/justclash/,$(ETC_FILES)) $(1)/etc/justclash/
	chmod 0600 \
		$(1)/etc/config/justclash \
		$(1)/etc/justclash/user.rulesets.json \
		$(1)/etc/justclash/user.block.rulesets.json

	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/etc/init.d/justclash $(1)/etc/init.d/

	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_BIN) ./files/etc/uci-defaults/99-justclash $(1)/etc/uci-defaults/

	$(INSTALL_DIR) $(1)/lib/upgrade/keep.d
	$(INSTALL_DATA) ./files/lib/upgrade/keep.d/justclash $(1)/lib/upgrade/keep.d/
endef

define Package/$(PKG_NAME)/conffiles
/etc/config/justclash
/etc/justclash/user.rulesets.json
/etc/justclash/user.block.rulesets.json
endef

define Package/$(PKG_NAME)/postrm
#!/bin/sh
# check if we are on real system
if [ -z "$${IPKG_INSTROOT}" ]; then
	[ -d "/tmp/justclash" ] && rm -rf "/tmp/justclash"
	[ -x "/etc/init.d/rpcd" ] && /etc/init.d/rpcd reload
fi
exit 0
endef

define Package/$(PKG_NAME)/postinst
#!/bin/sh
# check if we are on real system
if [ -z "$${IPKG_INSTROOT}" ]; then
	if ! /usr/bin/justclash config init; then
		echo "Failed to initialize JustClash credentials or permissions." >&2
		exit 1
	fi
	api_tls_cert=$$(uci -q get justclash.proxy.api_tls_cert)
	api_tls_key=$$(uci -q get justclash.proxy.api_tls_key)
	api_tls_cert=$${api_tls_cert:-/etc/justclash/api-cert.pem}
	api_tls_key=$${api_tls_key:-/etc/justclash/api-key.pem}
	if [ ! -s "$$api_tls_cert" ] || [ ! -s "$$api_tls_key" ]; then
		/usr/bin/justclash cert uhttpd || echo "Could not prepare controller TLS files from uhttpd; run 'justclash cert uhttpd' when its certificate is available." >&2
	fi
	[ -x "/etc/init.d/rpcd" ] && /etc/init.d/rpcd reload
	if [ "$${PKG_UPGRADE:-0}" = "1" ] && /etc/init.d/justclash running >/dev/null 2>&1; then
		/etc/init.d/justclash restart || exit 1
	fi
fi
exit 0
endef

$(eval $(call BuildPackage,$(PKG_NAME)))
