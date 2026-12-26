# Preserve the executable and private libraries exactly as recorded in the SBOM.
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none

Name: gigaputty
Version: %{app_version}
Release: 1
Summary: Native terminal and file transfer client
License: LicenseRef-GigaPuTTY
URL: https://github.com/argentumseven/gigaputty
ExclusiveArch: x86_64
# Private libraries must not satisfy dependencies of other packages.
AutoReqProv: no
Requires: /bin/sh
Requires: glibc%{?_isa} >= %{min_glibc}

%description
GigaPuTTY supports SSH, Telnet and serial sessions, tiled terminals,
configurable buttons and file transfers.

%install
mkdir -p "%{buildroot}"
cp -a "%{_topdir}/payload/." "%{buildroot}/"

%files
%defattr(-,root,root,-)
/usr/bin/gigaputty
/usr/lib/gigaputty
/usr/share/applications/gigaputty.desktop
/usr/share/pixmaps/gigaputty.png
/usr/share/doc/gigaputty
