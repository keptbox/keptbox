# The helper that reads the text in photos (ADR 0071): takes the paths of some pictures a line, answers the text of each.
# Started and fed by the KeptBox server. PaddleOCR's PP-OCRv5 models, run by OpenCV: one finds the lines, the other
# reads each, in the languages written with Latin letters.
# Usage: python3 texts.py <finds.onnx> <reads.onnx> <reads.yml>
import json
import os
import struct
import sys
import threading
from concurrent.futures import ThreadPoolExecutor

import cv2
import numpy

SIDE = 960  # the longer side of the picture lines are looked for in, as the model was taught; bigger letters it breaks up
WIDTHS = (160, 320, 480, 640, 960, 1280, 1920)  # a line is 48 high and is read in the first of these it fits; the time goes with it
LINES = 400  # at most, the largest first: a page of a newspaper takes a minute
EACH = 512 << 20  # the memory there has to be for each that works at once
SURE = 0.7  # below this a line is guessed at, not read

# The reading model leaves open how wide a line is, and OpenCV's importer cannot work out the sizes inside it then. So
# the width is written into the model before it is loaded, once for each width, and with it the one size that follows
# from it. The few functions here read and write as much of ONNX (Protocol Buffers) as that takes, and as `folded` does.


def number(data, at):
    value = shift = 0
    while True:
        byte = data[at]
        at += 1
        value |= (byte & 127) << shift
        shift += 7
        if byte < 128:
            return value, at


def fields(data):
    at = 0
    while at < len(data):
        key, at = number(data, at)
        kind = key & 7
        if kind == 0:
            value, at = number(data, at)
        elif kind == 2:
            size, at = number(data, at)
            value, at = data[at:at + size], at + size
        else:
            raise ValueError("not the model it should be")
        yield key >> 3, value


def written(value):
    out = bytearray()
    while True:
        low, value = value & 127, value >> 7
        out.append(low | (128 if value else 0))
        if not value:
            return bytes(out)


def message(parts):
    out = bytearray()
    for field, value in parts:
        if isinstance(value, int):
            out += written(field << 3) + written(value)
        else:
            out += written(field << 3 | 2) + written(len(value)) + bytes(value)
    return bytes(out)


def constant(name, values):
    tensor = message([(1, len(values)), (2, 7), (9, struct.pack("<%dq" % len(values), *values))])
    return message([(2, name.encode()), (4, b"Constant"), (5, message([(1, b"value"), (5, tensor), (20, 4)]))])


def texts(node, field):
    return [bytes(v).decode() for f, v in node if f == field]


def opened(model):
    whole = list(fields(memoryview(model)))
    return whole, list(fields(next(v for f, v in whole if f == 7)))


def closed(whole, graph):
    return message([(f, message(graph) if f == 7 else v) for f, v in whole])


def numbers(tensor):
    """A tensor of 32 bit floats; None for another."""
    parts = list(fields(tensor))
    data = next((v for f, v in parts if f in (4, 9)), None)
    if (2, 1) not in parts or data is None:
        return None
    return numpy.frombuffer(data, numpy.float32).reshape([v for f, v in parts if f == 1])


def folded(model):
    """The same model with less to do. The published ones add to, and multiply, what each convolution gives, up to three times
    over, by fixed numbers. These go into the convolution's own numbers here: a quarter of the time (measured 2026-12-24)."""
    whole, graph = opened(model)
    nodes = [list(fields(v)) for f, v in graph if f == 1]
    made = {name: node for node in nodes for name in texts(node, 2)}
    users = {}
    for node in nodes:
        for name in texts(node, 1):
            users.setdefault(name, []).append(node)
    for f, v in graph:
        if f == 12:  # what the model answers is used by whoever asks it
            users.setdefault(texts(list(fields(v)), 1)[0], []).extend([None, None])
    known = {texts(list(fields(v)), 8)[0]: numbers(v) for f, v in graph if f == 5}
    for node in nodes:
        if texts(node, 4) == ["Constant"]:
            known[texts(node, 2)[0]] = next((numbers(v) for a, v in fields(next(v for f, v in node if f == 5)) if a == 5), None)

    def fixed(name):
        while name in made and texts(made[name], 4)[0] in ("Identity", "Reshape"):
            name = texts(made[name], 1)[0]
        return known.get(name)

    replaced, gone, added = {}, set(), []
    for node in nodes:
        if texts(node, 4) != ["Conv"]:
            continue
        takes, (gives,) = texts(node, 1), texts(node, 2)
        weights = fixed(takes[1])
        plus = fixed(takes[2]) if len(takes) > 2 else numpy.zeros(1, numpy.float32)
        if weights is None or plus is None:
            continue
        plus, last, name, on_the_way, passed = plus.reshape(-1), gives, gives, [], []
        while len(users.get(name, [])) == 1:
            after = users[name][0]
            kind, passed = texts(after, 4)[0], passed + [name]
            if kind != "Identity":
                others = [fixed(n) for n in texts(after, 1) if n != name]
                if kind not in ("Add", "Mul") or len(others) != 1 or others[0] is None or others[0].size not in (1, len(weights)):
                    break
                by = others[0].reshape(-1)
                if kind == "Mul":
                    weights, plus = weights * by.reshape(-1, 1, 1, 1), plus * by
                else:
                    plus = plus + by
            name = texts(after, 2)[0]
            if kind != "Identity":
                last, on_the_way = name, passed
        if last == gives:
            continue
        gone.update(on_the_way[1:] + [last])
        own = ["folded.%s.%d" % (gives, i) for i in (0, 1)]
        for n, values in zip(own, (weights, numpy.broadcast_to(plus, len(weights)))):
            added.append((5, message([(1, d) for d in values.shape] + [(2, 1), (8, n.encode()), (9, values.astype(numpy.float32).tobytes())])))
        replaced[gives] = message([(1, n.encode()) for n in takes[:1] + own] + [(2, last.encode())] + [(f, v) for f, v in node if f not in (1, 2)])
    out = []
    for field, value in graph:
        if field == 1:
            name = texts(list(fields(value)), 2)[0]
            if name in gone:
                continue
            value = replaced.get(name, value)
        out.append((field, value))
    return closed(whole, out + added)


def with_width(model, width):
    whole, graph = opened(model)
    nodes = [list(fields(v)) for f, v in graph if f == 1]
    made = {name: node for node in nodes for name in texts(node, 2)}

    def source(name):
        while name in made and texts(made[name], 4) == ["Identity"]:
            name = texts(made[name], 1)[0]
        return name

    # Said outright: the shape the lines have again after the last attention, and that a norm's weights go along the
    # last of three dimensions, not the first.
    said, last = {}, None
    for node in nodes:
        if texts(node, 4) != ["Reshape"]:
            continue
        data, shape = texts(node, 1)
        if source(data).startswith("layer_norm"):
            said[shape] = [1, 1, -1]
        elif texts(made.get(source(shape), []), 4) == ["Concat"] and "layer_norm" in data:
            last = shape
    if last is None:
        raise ValueError("not the model it should be")
    said[last] = [1, 1, width // 8, 120]
    out_name = next(bytes(v).decode() for f, g in graph if f == 12 for q, v in fields(g) if q == 1)
    needed, wanted = set(), [out_name]
    while wanted:
        name = wanted.pop()
        if name in needed:
            continue
        needed.add(name)
        if name in made and name not in said:
            wanted += texts(made[name], 1)
    out = []
    for field, value in graph:
        if field == 1:
            names = texts(list(fields(value)), 2)
            if not needed & set(names):
                continue
            if names[0] in said:
                value = constant(names[0], said[names[0]])
        elif field == 11:
            name = next(v for f, v in fields(value) if f == 1)
            sizes = message([(1, message([(1, n)])) for n in (1, 3, 48, width)])
            value = message([(1, name), (2, message([(1, message([(1, 1), (2, sizes)]))]))])
        out.append((field, value))
    return closed(whole, out)


def letters(path):
    """What the model's answers stand for: nothing, the list in its settings, a space."""
    out, on = [""], False
    with open(path, encoding="utf-8") as file:
        for line in file:
            line = line.rstrip("\n")
            if line.strip() == "character_dict:":
                on = True
            elif on and line.startswith("  - "):
                v = line[4:]
                if len(v) > 1 and v[0] == v[-1] == "'":
                    v = v[1:-1].replace("''", "'")
                elif len(v) > 1 and v[0] == v[-1] == '"':
                    v = json.loads(v)
                out.append(v)
            elif on:
                break
    return out + [" "]


class Nets:
    """A model answers one at a time, so there are as many of each as are at work at once, and no more."""

    def __init__(self, load):
        self.load, self.free, self.lock = load, {}, threading.Lock()

    def ask(self, kind, blob):
        with self.lock:
            free = self.free.setdefault(kind, [])
            net = free.pop() if free else None
        net = net or self.load(kind)
        net.setInput(blob)
        answer = net.forward().copy()
        with self.lock:
            free.append(net)
        return answer


class Reader:
    """Looks for lines in several pictures, and reads several lines, at once. Each of these is done by one processor: shared out
    among them, one picture is ready sooner, and all of them later (measured 2026-12-24)."""

    def __init__(self, finds, reads, settings, workers=1):
        self.workers = ThreadPoolExecutor(workers)
        models = []
        for path in (finds, reads):
            with open(path, "rb") as file:
                models.append(folded(file.read()))
        self.letters = letters(settings)

        def load(model):
            return cv2.dnn.readNetFromONNX(numpy.frombuffer(model, numpy.uint8))

        self.finder = Nets(lambda _: load(models[0]))
        self.reader = Nets(lambda width: load(with_width(models[1], width)))

    def lines(self, image):
        """The four corners of each line, from the top left one on, the way it is read."""
        height, width = image.shape[:2]
        scale = min(1, SIDE / max(height, width))
        w, h = max(32, round(width * scale / 32) * 32), max(32, round(height * scale / 32) * 32)
        small = cv2.resize(image, (w, h), interpolation=cv2.INTER_AREA).astype(numpy.float32) / 255
        small = (small - numpy.array([0.485, 0.456, 0.406], numpy.float32)) / numpy.array([0.229, 0.224, 0.225], numpy.float32)
        found = self.finder.ask(0, small.transpose(2, 0, 1)[None])[0, 0]
        outlines, _ = cv2.findContours((found > 0.3).astype(numpy.uint8), cv2.RETR_LIST, cv2.CHAIN_APPROX_SIMPLE)
        for outline in sorted(outlines, key=cv2.contourArea, reverse=True)[:LINES]:
            centre, (across, down), angle = cv2.minAreaRect(outline)
            if min(across, down) < 3:
                continue
            x, y, bw, bh = cv2.boundingRect(outline)
            inside = numpy.zeros((bh, bw), numpy.uint8)
            cv2.drawContours(inside, [outline - [x, y]], -1, 1, -1)
            if found[y:y + bh, x:x + bw][inside > 0].mean() < 0.6:
                continue
            # What it marks is the middle of the letters: as much wider as the model was taught with.
            more = across * down * 1.5 / (across + down)
            corners = cv2.boxPoints((centre, (across + more, down + more), angle)) * [width / w, height / h]
            corners = sorted(corners.tolist())
            left, right = sorted(corners[:2], key=lambda p: p[1]), sorted(corners[2:], key=lambda p: p[1])
            yield numpy.array([left[0], right[0], right[1], left[1]], numpy.float32)

    def cut(self, image, corners):
        """The line by itself, lying flat and 48 high; None when it is too small to be one."""
        a, b, c, d = corners
        across = int(max(numpy.linalg.norm(a - b), numpy.linalg.norm(d - c)))
        down = int(max(numpy.linalg.norm(a - d), numpy.linalg.norm(b - c)))
        if across < 8 or down < 8:
            return None
        flat = numpy.array([[0, 0], [across, 0], [across, down], [0, down]], numpy.float32)
        cut = cv2.warpPerspective(image, cv2.getPerspectiveTransform(corners, flat), (across, down), flags=cv2.INTER_CUBIC, borderMode=cv2.BORDER_REPLICATE)
        if down >= across * 1.5:  # written upwards, as on the back of a book
            cut = numpy.rot90(cut)
            across, down = down, across
        wide = max(16, round(48 * across / down))
        return cv2.resize(cut, (min(wide, WIDTHS[-1]), 48))

    def line(self, cut):
        wide = cut.shape[1]
        width = next(w for w in WIDTHS if w >= wide)
        blob = numpy.zeros((1, 3, 48, width), numpy.float32)
        blob[0, :, :, :wide] = (cut.astype(numpy.float32).transpose(2, 0, 1) / 255 - 0.5) / 0.5
        answer = self.reader.ask(width, blob)[0]
        if answer.shape[1] != len(self.letters):
            raise ValueError("the model and its letters do not go together")
        best, sure = answer.argmax(1), answer.max(1)
        kept = (best != 0) & numpy.r_[True, best[1:] != best[:-1]]
        if not kept.any() or sure[kept].mean() < SURE:
            return ""
        text = "".join(self.letters[i] for i in best[kept]).strip()
        return text if any(c.isalnum() for c in text) else ""

    def find(self, path):
        """The lines of a picture, each with where it is, not read yet. The picture itself is let go."""
        image = cv2.imread(path, cv2.IMREAD_COLOR)
        if image is None:
            raise ValueError("the picture cannot be read")
        cuts = [(corners, self.cut(image, corners)) for corners in self.lines(image)]
        return [(corners, self.workers.submit(self.line, cut)) for corners, cut in cuts if cut is not None]

    def texts(self, paths):
        """What each picture says, or what is wrong with it: one picture's trouble is not the others'."""
        out = []
        for found in [self.workers.submit(self.find, path) for path in paths]:
            try:
                out.append({"text": self.text(found.result())})
            except Exception as e:
                out.append({"error": str(e)})
        return out

    def text(self, found):
        read = []
        for corners, line in found:
            text = line.result()
            if text:
                read.append((float(corners[:, 1].mean()), float(corners[0, 0]), float(numpy.linalg.norm(corners[0] - corners[3])), text))
        # As one reads: rows from the top, each from the left.
        rows = []
        for y, x, tall, text in sorted(read):
            if rows and y - rows[-1][0] < 0.6 * min(tall, rows[-1][1]):
                rows[-1][2].append((x, text))
            else:
                rows.append((y, tall, [(x, text)]))
        return "\n".join(" ".join(t for _, t in sorted(row)) for _, _, row in rows)


def why(e):
    """What went wrong at the start, for the administrator. Tried: 4.6 cannot, 4.10, 4.11 and 4.14 can."""
    if tuple(int(x) for x in cv2.__version__.split(".")[:2]) < (4, 10):
        return "OpenCV %s is too old to read text, it takes 4.10 or newer" % cv2.__version__
    # OpenCV ends some of its messages with a lone sign: the first line that says something.
    lines = [x.strip() for x in str(e).splitlines() if len(x.strip()) > 3]
    return "OpenCV %s cannot run the models: %s" % (cv2.__version__, (lines or [type(e).__name__])[0][:300])


def workers():
    """How much to do at once: as much as there are processors, up to eight, and as there is memory for."""
    many = min(8, len(os.sched_getaffinity(0)) if hasattr(os, "sched_getaffinity") else os.cpu_count() or 1)
    free = []
    try:
        with open("/proc/meminfo") as file:
            free += [int(x.split()[1]) << 10 for x in file if x.startswith("MemAvailable:")]
        with open("/sys/fs/cgroup/memory.max") as file:  # what a container may have
            free += [int(x) for x in file if x.strip().isdigit()]
    except OSError:
        pass
    return max(1, min(many, min(free, default=2 << 30) // EACH))


def main():
    try:
        # Whoever uses the server meanwhile goes first; a tenth of the time is left on a busy one, so no photo runs out of it.
        if hasattr(os, "nice"):
            os.nice(10)
        cv2.setNumThreads(1)
        reader = Reader(*sys.argv[1:4], workers())
        # Tried once before saying ready: a model this OpenCV cannot run fails here, not on every photo.
        blank = numpy.full((96, 320, 3), 255, numpy.uint8)
        list(reader.lines(blank))
        reader.line(blank[:48])
    except Exception as e:
        print(json.dumps({"error": why(e)}), flush=True)
        sys.exit(1)
    print(json.dumps({"ready": cv2.__version__}), flush=True)
    for line in sys.stdin:
        print(json.dumps({"texts": reader.texts(json.loads(line)["paths"])}), flush=True)


if __name__ == "__main__":
    main()
