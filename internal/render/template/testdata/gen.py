# Dev-only: writes two 1080x1920 PNGs (banded colours) next to this script.
import zlib, struct, sys, os
W, H = 1080, 1920
def png(path, c1, c2):
    rows = []
    for y in range(H):
        t = (y // 120) % 2
        c = c1 if t == 0 else c2
        row = bytes([0]) + bytes(c) * W
        rows.append(row)
    raw = b''.join(rows)
    def chunk(tag, data):
        return struct.pack('>I', len(data)) + tag + data + struct.pack('>I', zlib.crc32(tag + data))
    with open(path, 'wb') as f:
        f.write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', W, H, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(raw, 9)) + chunk(b'IEND', b''))
d = os.path.dirname(os.path.abspath(__file__))
png(os.path.join(d, 'a.png'), (30, 60, 120), (60, 110, 190))
png(os.path.join(d, 'b.png'), (120, 40, 60), (190, 80, 100))
