"""Generate the synthetic Kaarnisto family photos on Vertex AI (gemini-3-pro-image).

docs/16-demo.md §2.7. The present-day portraits ("anchors") come first; the
period photos pass them as identity references so each face ages consistently.
Needs gcloud signed in with access to kodama-500509. Writes JPEGs (1600 px) to
demo/out/photos; copy the chosen ones to
data/memorome-starter/donor-aina/raw/media/photos/.

usage: python3 demo/family_photos.py anchors|period|edit [name ...]

13 Nov redo (docs/16-demo.md §2.7): seven photos had a factual slip or a face
Google Lens likened to a real person; their prompts below are the fixed ones.
"""
import base64, json, os, subprocess, sys, pathlib, concurrent.futures, urllib.request, time

# KODAMA_PHOTOS_OUT points at a copy of the set when redoing photos, so the
# approved ones are not overwritten; references are read from the same folder.
OUT = pathlib.Path(os.environ.get("KODAMA_PHOTOS_OUT") or pathlib.Path(__file__).parent / "out" / "photos")
OUT.mkdir(parents=True, exist_ok=True)
MODEL = "gemini-3-pro-image"
URL = f"https://aiplatform.googleapis.com/v1/projects/kodama-500509/locations/global/publishers/google/models/{MODEL}:generateContent"

COMMON = (
    " The people are fictional, ordinary Finnish people with everyday, unremarkable faces; they must not"
    " resemble any real, famous or recognisable person. No text, captions, date stamps, logos or watermarks in the image."
    " Photorealistic, an authentic family snapshot, not a studio glamour shot, not an illustration."
)

AINA = ("Aina, a Finnish woman born in 1953: slim, straight ash-blonde hair, grey-blue eyes, strong straight"
        " eyebrows, a dry half-smile, practical clothes")
ELIAS = ("Elias, a Finnish man born in 1948: tall and lean, long face, dark-blond hair, calm serious eyes,"
         " a railwayman")
KAISA = ("Kaisa, a Finnish woman born in 1978, Aina's daughter: dark-blonde hair, her mother's straight"
         " eyebrows, light freckles, direct gaze")
MIKKO = ("Mikko, a Finnish man born in 1981, Aina's son: tall like his father, dark-blond short beard,"
         " round tortoiseshell glasses")
MARTTA = ("Martta, a Finnish seamstress born in 1928, Aina's mother: small, dark hair in a low bun, sharp"
          " eyes, a tape measure around her neck, pins on her lapel")
EERO = "Eero, a Finnish young man born in 2006, Kaisa's son: lanky, messy light-brown hair"

ANCHORS = {
    "aina-2026": (f"{AINA}, now aged 73 with silver hair cut short and swept back off her forehead (no fringe, no bob), reading glasses on a cord, a hand-knitted"
                  " wool cardigan over a linen blouse, sitting at her wooden kitchen table in a Tampere"
                  " apartment, autumn window light, a folded linen tablecloth and a coffee cup. A recent"
                  " smartphone photo taken by family, 2026, natural colour, slight softness.", []),
    "kaisa-2026": (f"{KAISA}, now aged 48, shoulder-length dark-blonde hair worn loose and tucked behind one ear, a dark wool blazer over a t-shirt, standing between"
                   " working looms in a bright weaving hall of a small Finnish linen and wool mill, threads"
                   " and warp beams around her. A recent digital photo, 2026.", []),
    "mikko-2025": (f"{MIKKO}, aged 44, an architect, in a Stockholm apartment kitchen with drawings of a school"
                   " on the table, grey Nordic daylight. A recent digital photo, 2025.", []),
    "eero-2025": (f"{EERO}, aged 19, in a hoodie, laughing while explaining something on his phone at a"
                  " family Christmas table in Tampere, candles and a straw ornament. He is the only person in the frame. Smartphone photo,"
                  " Christmas 2025, warm low light, a little noise.", []),
    "elias-2019": (f"{ELIAS}, aged 71, grey hair thinning on top, white stubble, a flat cap and a worn wool"
                   " sweater, sitting on a small wooden pier at a Finnish lake cottage in summer, birches"
                   " behind him. A digital compact-camera photo from 2019, slightly oversaturated.", []),
    "martta-1972": (f"{MARTTA}, aged 44, at her treadle sewing machine in a small Tampere sewing room, fabric"
                    " and a dress form behind her, looking up at the camera unimpressed. A 1972 black-and-white"
                    " 35mm photograph printed on matte paper: visible grain, soft focus, a fold crease"
                    " across one corner, slight yellowing of the print.", []),
}

# Edits of an existing photo: the photo itself is the only reference, and the
# prompt names the one change.
EDITS = {
    "kaisa-2026": "Reproduce this exact photo, the same woman, face, hair, pose, blazer, looms and light, changing one"
                  " thing: her t-shirt is plain dark grey with no print, letters or graphic.",
    "midsummer-2024": "Reproduce this exact photo, the same people, faces, poses and light, changing one thing: the"
                      " younger woman's t-shirt under her green jacket is plain, with no print, letters or graphic.",
}

PERIOD = {
    "dance-1972": (f"Aina aged 19 dancing a waltz with Elias aged 24 at a crowded Saturday dance hall in"
                   " Tampere, May 1972. She is laughing over her shoulder at a friend; he is concentrating,"
                   " as if counting the steps. Hairstyles and clothes of 1972 Finland. A black-and-white"
                   " 35mm snapshot with on-camera flash: heavy grain, motion blur in the background dancers,"
                   " deep shadows, a small scratch and a dust speck on the print.",
                   ["aina-2026", "elias-2019"]),
    "wedding-1975": ("Aina aged 22 and Elias aged 27 on their wedding day in 1975 (Elias must look 27: a young man, smooth skin, no lines, full dark-blond hair) in Tampere, standing outside a"
                     " plain church door; she holds a small bouquet of lilies of the valley, he wears a dark"
                     " suit that is slightly too big. A 1975 colour print that has faded: magenta and orange"
                     " colour shift, lifted blacks, rounded white border corners, light surface scuffs.",
                     ["aina-2026", "elias-2019"]),
    "elias-fireman-1970": ("Elias as a young man of 22, smooth-faced, as a locomotive fireman of the Finnish State Railways in about 1970,"
                           " in work overalls and cap, soot on his face and hands, leaning out of the cab of a"
                           " locomotive in a railway yard. A black-and-white 1970 photograph: grain, slight"
                           " underexposure, a creased corner, silvering at the edges.",
                           ["wedding-1975"]),
    "looms-1986": ("Aina aged 33 in 1986 standing proudly beside exactly two (two, and no other loom anywhere in the room) old second-hand wooden-and-iron weaving"
                   " looms in an empty, shabby brick dye-house building with peeling paint and tall windows,"
                   " hair in a 1980s cut, a sweater with rolled sleeves. A 1986 colour negative print: warm"
                   " orange cast, soft contrast, fine grain, a date-less amateur snapshot, slight light leak at"
                   " one edge.",
                   ["aina-2026"]),
    "sunday-table-1986": ("A Sunday dinner in 1986 at Martta's small apartment in Tampere: Martta, now 58, sets a"
                          " good china plate in front of Elias, a man of 38 with dark-blond hair and no grey, at a table with a crocheted tablecloth"
                          " laid for exactly three people; Martta's dark hair is only starting to grey. Aina, 33, the same woman as in"
                          " the 1986 looms photo, with the same short ash-blonde 1980s haircut, watches from across the table, half-smiling. 1980s interior. A 1986"
                          " colour print with yellow-green cast, flash glare on the plates, slight blur.",
                          ["martta-1972", "wedding-1975", "looms-1986"]),
    "cottage-1987": ("A family summer at a wooden lake cottage on Lake Pyhäjärvi, Finland, in 1987: Elias, a man of 39"
                     " with dark-blond hair and no cap, oars over his shoulder by a rowing boat at the pier; Aina, 34, in a swimsuit"
                     " and towel, dripping from a swim; Kaisa, 9, and Mikko, 6, running on the pier. Birches,"
                     " evening sun. A late-1980s colour print, faded with a strong red-orange shift, grain, a"
                     " corner torn off and a thumbprint on the surface.",
                     ["wedding-1975", "looms-1986", "kaisa-2026", "mikko-2025"]),
    "roof-1988": ("Night, autumn 1988: Elias, 40, in a railway work jacket, on a wooden ladder in an old brick"
                  " dye-house, emptying a bucket of rainwater caught from a leaking roof over two weaving looms"
                  " covered with plastic sheets; buckets on the floor. A 1988 colour snapshot with harsh"
                  " on-camera flash, dark falloff, red-eye, grain, a slightly tilted frame.",
                  ["wedding-1975"]),
    "kaisa-2003": ("Kaisa, 25, the same woman as in her 2026 reference with the same face and dark-blonde hair, in 2003 learning to thread a loom in a Finnish weaving mill, an older weaver"
                   " showing her, both concentrating. A 2003 early digital compact-camera photo: low"
                   " resolution feel, slightly blown highlights, cool white balance, a little JPEG noise.",
                   ["kaisa-2026"]),
    "kaisa-eero-2006": ("Kaisa, 28, the same woman as in her 2026 reference with the same face and dark-blonde hair tied up, holding her newborn son Eero in a Tampere hospital room in 2006, tired and"
                        " happy, Aina, 53, leaning in beside her; Aina looks her real age, a woman in her early fifties, not elderly: her ash-blonde hair is only lightly greying. A 2006 digital compact-camera photo with a"
                        " yellowish indoor cast, flash, mild noise.",
                        ["kaisa-2026", "aina-2026"]),
    "weaving-hall-2009": ("October 2009: Aina, 56, looking her real age, a woman in her mid-fifties with short ash-blonde hair turning grey, standing among weavers in the weaving hall of her linen and wool"
                          " mill in Tampere, reading a one-page letter aloud; the weavers listen, some with"
                          " arms folded. Looms with linen warps behind. A 2009 digital compact-camera photo:"
                          " fluorescent light with a green cast, slight motion blur, shallow dynamic range. No brand names, logos, stripes or"
                          " printing on anyone's clothes.",
                          ["aina-2026"]),
    "midsummer-2024": ("Midsummer 2024 in the yard of a small Finnish weaving mill: Aina, 71, with her short silver"
                       " hair swept back as in her reference, her hand on the shoulder of her daughter Kaisa, 46, whose hair is loose to her"
                       " shoulders, in front of the staff, weavers of mixed ages and mostly women in their forties to sixties, gathered for the"
                       " announcement that Kaisa will take over; birch branches tied to the door for"
                       " Midsummer, bright evening light. A 2024 smartphone photo, vivid, slightly"
                       " over-sharpened.",
                       ["aina-2026", "kaisa-2026"]),
}


def token() -> str:
    return subprocess.run(["gcloud", "auth", "print-access-token"], capture_output=True, text=True,
                          check=True).stdout.strip()


def gen(name: str, prompt: str, refs: list[str], tok: str) -> str:
    parts = []
    for r in refs:
        parts.append({"inlineData": {"mimeType": "image/jpeg",
                                     "data": base64.b64encode((OUT / f"{r}.jpg").read_bytes()).decode()}})
    lead = ""
    if refs:
        lead = ("The reference photos show these fictional people (in order: " + ", ".join(refs)
                + "; the name ends with the year of the photo). Keep each person's face, bone structure and"
                " features recognisably the same, but at exactly the age and in the era described: make"
                " younger people look their real age, smooth-skinned and with full hair. ")
    parts.append({"text": lead + prompt + COMMON})
    body = {"contents": [{"role": "user", "parts": parts}],
            "generationConfig": {"responseModalities": ["IMAGE"], "imageConfig": {"aspectRatio": "4:3"}}}
    for attempt in range(8):
        req = urllib.request.Request(URL, data=json.dumps(body).encode(), method="POST",
                                     headers={"Authorization": f"Bearer {tok}", "Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=300) as resp:
                d = json.load(resp)
            for p in d["candidates"][0]["content"]["parts"]:
                if "inlineData" in p:
                    png = OUT / f"{name}.png"
                    png.write_bytes(base64.b64decode(p["inlineData"]["data"]))
                    subprocess.run(["sips", "-s", "format", "jpeg", "-s", "formatOptions", "85", "-Z", "1600",
                                    str(png), "--out", str(OUT / f"{name}.jpg")], capture_output=True, check=True)
                    png.unlink()
                    return f"{name}: ok"
            return f"{name}: no image ({str(d)[:200]})"
        except Exception as e:  # noqa: BLE001
            err = e.read().decode()[:200] if hasattr(e, "read") else str(e)
            time.sleep(20 * (attempt + 1))
    return f"{name}: failed ({err})"


if __name__ == "__main__":
    which = sys.argv[1]
    if which == "edit":
        tok = token()
        for n in sys.argv[2:]:
            print(gen(n, EDITS[n], [n], tok), flush=True)
        sys.exit(0)
    table = ANCHORS if which == "anchors" else PERIOD
    names = sys.argv[2:] or list(table)
    tok = token()
    with concurrent.futures.ThreadPoolExecutor(1) as ex:
        for r in ex.map(lambda n: gen(n, table[n][0], table[n][1], tok), names):
            print(r, flush=True)
