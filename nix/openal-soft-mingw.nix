# OpenAL Soft built for Windows (x86_64, MinGW) as a static library.
# nixpkgs only builds OpenAL Soft for Linux and macOS, so this builds the
# same release from source with only the Windows sound backends.
{ stdenv, cmake, ninja, src, version }:

stdenv.mkDerivation {
  pname = "openal-soft-mingw";
  inherit version src;

  nativeBuildInputs = [ cmake ninja ];

  cmakeFlags = [
    "-DLIBTYPE=STATIC"
    "-DALSOFT_UTILS=OFF"
    "-DALSOFT_EXAMPLES=OFF"
    "-DALSOFT_TESTS=OFF"
    "-DALSOFT_INSTALL_EXAMPLES=OFF"
    "-DALSOFT_INSTALL_UTILS=OFF"
    "-DALSOFT_EMBED_HRTF_DATA=ON"
    "-DALSOFT_BACKEND_WASAPI=ON"
    "-DALSOFT_REQUIRE_WASAPI=ON"
    "-DALSOFT_BACKEND_DSOUND=ON"
    "-DALSOFT_BACKEND_WINMM=ON"
    "-DALSOFT_BACKEND_WAVE=ON"
    "-DALSOFT_BACKEND_PIPEWIRE=OFF"
    "-DALSOFT_BACKEND_PULSEAUDIO=OFF"
    "-DALSOFT_BACKEND_JACK=OFF"
    "-DALSOFT_BACKEND_SDL2=OFF"
    "-DALSOFT_BACKEND_SDL3=OFF"
    "-DALSOFT_BACKEND_PORTAUDIO=OFF"
  ];

  # cgo in go-openal links with -lopenal32; MinGW's linker on a Linux file
  # system is case sensitive, and OpenAL Soft names the archive OpenAL32.
  postInstall = ''
    if [ -e $out/lib/libOpenAL32.a ] && [ ! -e $out/lib/libopenal32.a ]; then
      ln -s libOpenAL32.a $out/lib/libopenal32.a
    fi
    ls -la $out/lib
  '';
}
