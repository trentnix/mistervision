#!/bin/bash
set -eu

PREFIX=/build/sysroot
mkdir -p "$PREFIX"

# pkg-config must search our sysroot
export PKG_CONFIG=pkg-config
export PKG_CONFIG_PATH=$PREFIX/lib/pkgconfig
export PKG_CONFIG_LIBDIR=$PREFIX/lib/pkgconfig

MPLAYER_VER=1.5+svn38681
MPLAYER_SHA256=6c6a8b34be6ce976c49996de6e44143081e514566e3fc87f59adc213c90cc801
FFMPEG_VER=7.1.6
FFMPEG_SHA256=d1406dea139dba8b99409d78222272fe25fe30cc5dad7e11c70874f45e4ed17f

fetch_source() {
    local archive=$1 url=$2 checksum=$3
    if [ ! -f "$archive" ]; then
        wget -q -O "$archive" "$url"
    fi
    echo "$checksum  $archive" | sha256sum -c -
}

# ── MPlayer ──────────────────────────────────────────────────────────────────
# Video uses a Jellyfin transcode through a pipe. Music uses the original
# stream through the local Go proxy. Neither needs physical disc support.
echo "=== Building MPlayer $MPLAYER_VER with FFmpeg $FFMPEG_VER ==="
fetch_source MPlayer-source.tar.xz "https://deb.debian.org/debian/pool/main/m/mplayer/mplayer_${MPLAYER_VER}.orig.tar.xz" "$MPLAYER_SHA256"
fetch_source FFmpeg-source.tar.xz "https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VER.tar.xz" "$FFMPEG_SHA256"
mkdir -p mplayer/ffmpeg
tar -xf MPlayer-source.tar.xz --strip-components=1 -C mplayer
tar -xf FFmpeg-source.tar.xz --strip-components=1 -C mplayer/ffmpeg
cd mplayer
printf '%s\n' "$MPLAYER_VER" > VERSION

cp /build/vo_fbdev.c /build/font8x8.h libvo/
cp /build/vf_mistervision.c /build/mistervision_captions.h libmpcodecs/
patch --batch --forward --fuzz=0 libvo/vo_fbdev.c /build/vo_fbdev_go.patch
patch --batch --forward --fuzz=0 libvo/vo_fbdev.c /build/vo_fbdev_interlaced.patch
for patch_name in mplayer_captions mplayer_picture mplayer_go mplayer_overlay_refresh \
    mplayer_audio_gapless mplayer_music_output swscale_arm_return; do
    patch -p1 --batch --forward --fuzz=0 < "/build/$patch_name.patch"
done

./configure \
    --target=arm-linux-gnueabihf \
    --cc=arm-linux-gnueabihf-gcc \
    --as=arm-linux-gnueabihf-gcc \
    --ar=arm-linux-gnueabihf-ar \
    --nm=arm-linux-gnueabihf-nm \
    --ranlib=arm-linux-gnueabihf-ranlib \
    --prefix=$PREFIX \
    --extra-cflags="-march=armv7-a -mfpu=neon -mfloat-abi=hard -O2 -I$PREFIX/include" \
    --extra-ldflags="-L$PREFIX/lib" \
    --disable-mencoder \
    --disable-x11 \
    --disable-xv \
    --disable-gl \
    --disable-sdl \
    --disable-gui \
    --disable-png \
    --disable-jpeg \
    --disable-gif \
    --disable-lirc \
    --disable-lircc \
    --disable-joystick \
    --disable-tv \
    --disable-pvr \
    --disable-radio \
    --disable-ossaudio \
    --disable-arts \
    --disable-esd \
    --disable-nas \
    --disable-openal \
    --disable-jack \
    --disable-ladspa \
    --disable-libdv \
    --disable-speex \
    --disable-theora \
    --disable-toolame \
    --disable-twolame \
    --disable-dvdnav \
    --disable-dvdread \
    --enable-fbdev \
    --enable-alsa

make -j"$(nproc)"

arm-linux-gnueabihf-strip mplayer
cp mplayer /build/mplayer-arm
if [ -n "${OUTPUT_DIR:-}" ]; then
    cp mplayer "$OUTPUT_DIR/mistervision-mplayer-arm"
    cp ../MPlayer-source.tar.xz "$OUTPUT_DIR/mistervision-mplayer-source.tar.xz"
    cp ../FFmpeg-source.tar.xz "$OUTPUT_DIR/mistervision-ffmpeg-source.tar.xz"
    {
        echo "MPlayer source: $MPLAYER_VER"
        echo "MPlayer source SHA256: $MPLAYER_SHA256"
        printf 'Bundled FFmpeg: '
        cat ffmpeg/RELEASE
        echo "FFmpeg source SHA256: $FFMPEG_SHA256"
        arm-linux-gnueabihf-gcc --version | head -1
    } > "$OUTPUT_DIR/mistervision-mplayer-build.txt"
fi
echo "=== Done: /build/mplayer-arm ==="
