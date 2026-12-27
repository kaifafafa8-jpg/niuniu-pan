#!/bin/sh
# What the trial app (src/debug) serves to itself, into build/trial. Needs node 22.18 or newer, ffmpeg with libx264, openssl and a JDK.
# Then: ./gradlew assembleDebug -Pdrive=https://localhost:8441 (the old drive; 8442 is the new one).
set -e
cd "$(dirname "$0")"
out=$PWD/build/trial
rm -rf "$out"
mkdir -p "$out/assets/film" "$out/res/raw"

(cd ../web/shell && npm ci && npm run build)
cp -r ../web/shell/dist "$out/assets/shell"
node lists.ts "$out/assets"
ffmpeg -loglevel error -f lavfi -i testsrc2=s=320x180:r=24:d=5 -c:v libx264 -pix_fmt yuv420p "$out/assets/find.mp4"

keytool -genkeypair -alias localhost -keyalg EC -groupname secp256r1 -dname CN=localhost -ext san=dns:localhost -validity 36500 \
  -J-Dkeystore.pkcs12.legacy -storetype PKCS12 -keystore "$out/assets/localhost.p12" -storepass localhost
keytool -exportcert -alias localhost -keystore "$out/assets/localhost.p12" -storepass localhost -file "$out/res/raw/localhost.crt"

# Two films, one lying and one standing, with a beep every second; encrypted as docs/contract.md says (HLS 参数).
cd "$out/assets/film"
film() {
  openssl rand 16 > "$1.key"
  printf '%s\n' "$1.key" "$1.key" > info
  ffmpeg -loglevel error -y -f lavfi -i "testsrc2=s=$2:r=24:d=60" -f lavfi -i "aevalsrc='0.2*sin(2*PI*660*t)*lt(mod(t,1),0.1)':s=44100:d=60" \
    -c:v libx264 -profile:v main -pix_fmt yuv420p -crf 32 -g 48 -c:a aac -b:a 48k \
    -f hls -hls_time 10 -hls_playlist_type vod -hls_flags periodic_rekey -hls_key_info_file info -hls_segment_filename "$1-%d.ts" "$1.m3u8"
}
film 1 640x360
film 2 360x640
rm info
