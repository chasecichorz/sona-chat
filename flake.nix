{
  description = "Sona Chat: a talking Mumble client for Windows, based on Storm Dragon's Barnard, in a native, screen reader friendly window";

  # The same nixpkgs as Sona at the time of writing, so the MinGW cross
  # compiler comes from the same build.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/d33083e70a19ddc785e800fe616d5458c4651efb";

  outputs = { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = import nixpkgs { inherit system; };
      lib = pkgs.lib;
      win = pkgs.pkgsCross.mingw-msvcrt-x86_64;

      version = "0.3.0";

      # Windows libraries, built as static archives so that SonaChat.exe
      # needs as few DLLs as possible.
      openal-mingw = win.callPackage ./nix/openal-soft-mingw.nix {
        src = pkgs.openal-soft.src;
        version = pkgs.openal-soft.version;
      };
      opus-mingw = win.libopus.overrideAttrs (old: {
        mesonFlags = (old.mesonFlags or [ ]) ++ [ "-Ddefault_library=static" ];
      });
      rnnoise-mingw = win.rnnoise.overrideAttrs (old: {
        configureFlags = (old.configureFlags or [ ]) ++ [ "--enable-static" "--disable-shared" ];
        # nixpkgs copies a Linux demo program that a Windows build names .exe.
        postInstall = "";
      });

      src = lib.cleanSourceWith {
        src = ./.;
        filter = path: type:
          let base = baseNameOf path; in
          !(lib.hasSuffix ".syso" base) && base != "result" && !(lib.hasPrefix "result-" base);
      };

      vendorHash = "sha256-jIksvqa4zUesSIOzCPBK+Wj+3m6dhSrv13Bh/j9ESlU=";

      # Barnard's terminal client, the headless test client and the shared
      # code, built for Linux. Proves the shared code still builds there.
      barnard-linux = pkgs.buildGoModule {
        pname = "barnard-shared-linux";
        inherit version src vendorHash;
        nativeBuildInputs = [ pkgs.pkg-config ];
        buildInputs = [ pkgs.openal pkgs.libopus pkgs.rnnoise ];
        tags = [ "nolibopusfile" ];
        subPackages = [ "." "cmd/barnard-headless" "cmd/sona-chat-engine" ];
        doCheck = false;
        meta.mainProgram = "barnard-headless";
      };

      # How to cross compile for 64-bit Windows with cgo.
      winEnv = {
        GOOS = "windows";
        GOARCH = "amd64";
        CGO_ENABLED = "1";
        CC = "x86_64-w64-mingw32-gcc";
        CXX = "x86_64-w64-mingw32-g++";
        PKG_CONFIG_PATH = lib.concatStringsSep ":" [
          "${openal-mingw}/lib/pkgconfig"
          "${lib.getDev opus-mingw}/lib/pkgconfig"
          "${lib.getDev rnnoise-mingw}/lib/pkgconfig"
        ];
        PKG_CONFIG_LIBDIR = "/nonexistent";
        # OpenAL Soft is linked in statically.
        CGO_CFLAGS = "-DAL_LIBTYPE_STATIC -I${openal-mingw}/include";
        CGO_LDFLAGS = "-L${openal-mingw}/lib";
        GOFLAGS = "-tags=nolibopusfile";
      };
      # Tools that run on Linux; the cross stdenv adds the MinGW compiler
      # and its Windows headers itself.
      winTools = [ win.buildPackages.go win.buildPackages.pkg-config ];

      # Built with the cross build environment, so the MinGW compiler,
      # windres and objdump for Windows are there. nixpkgs' buildGoModule
      # does not allow Windows as the target, so this is a plain build that
      # uses the Go modules already fetched for the Linux build.
      sona-chat = win.stdenv.mkDerivation {
        pname = "sona-chat";
        inherit version src;
        nativeBuildInputs = [ pkgs.go win.buildPackages.pkg-config ];
        env = winEnv // {
          GOFLAGS = "-mod=vendor -tags=nolibopusfile";
          GOPROXY = "off";
          GOTOOLCHAIN = "local";
        };
        configurePhase = ''
          runHook preConfigure
          export GOCACHE=$TMPDIR/go-cache GOPATH=$TMPDIR/go
          cp -r ${barnard-linux.goModules} vendor
          chmod -R u+w vendor
          runHook postConfigure
        '';
        buildPhase = ''
          runHook preBuild
          x86_64-w64-mingw32-windres -O coff -i cmd/barnard-windows/barnard.rc \
            -o cmd/barnard-windows/rsrc_windows_amd64.syso
          ldflags="-s -w -H windowsgui -X main.version=${version}"
          ldflags="$ldflags -extldflags '-static -lstdc++ -lwinmm -lole32 -luuid -lavrt'"
          go build -trimpath -tags nolibopusfile -ldflags "$ldflags" \
            -o SonaChat.exe ./cmd/barnard-windows
          go build -trimpath -tags nolibopusfile \
            -ldflags "-s -w -extldflags '-static -lstdc++ -lwinmm -lole32 -luuid -lavrt'" \
            -o barnard-headless.exe ./cmd/barnard-headless
          runHook postBuild
        '';
        installPhase = ''
          runHook preInstall
          mkdir -p "$out/Sona Chat" $out/test
          cp SonaChat.exe "$out/Sona Chat/"
          cp README.txt "$out/Sona Chat/README.txt"
          cp LICENSE "$out/Sona Chat/LICENSE.txt"
          cp barnard-headless.exe $out/test/
          # Every DLL SonaChat.exe still needs must come from Windows itself.
          x86_64-w64-mingw32-objdump -p "$out/Sona Chat/SonaChat.exe" | grep 'DLL Name' | sort -u > $out/test/dlls.txt
          runHook postInstall
        '';
      };

      sona-chat-zip = pkgs.runCommand "sona-chat-${version}-zip"
        { nativeBuildInputs = [ pkgs.zip ]; } ''
        mkdir -p $out
        cd ${sona-chat}
        zip -r -X $out/Sona-Chat-${version}.zip "Sona Chat"
      '';
    in
    {
      packages.${system} = {
        default = sona-chat-zip;
        inherit sona-chat sona-chat-zip barnard-linux openal-mingw opus-mingw rnnoise-mingw;
      };

      devShells.${system} = {
        default = pkgs.mkShell {
          packages = [ pkgs.go pkgs.gcc pkgs.pkg-config pkgs.openal pkgs.libopus pkgs.rnnoise ];
        };
        # nix develop .#windows, then go build ./cmd/barnard-windows
        windows = win.mkShell ({ nativeBuildInputs = winTools; } // winEnv);
      };
    };
}
