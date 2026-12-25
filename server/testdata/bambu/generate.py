"""生成打印机消息序列，供 Recorder.java 录制。全部是合成数据。用法见同目录 README.md。"""
import json
import pathlib
import random
import sys

ROOT = pathlib.Path(__file__).resolve().parents[3]
SAMPLES = ROOT / "backend/src/test/resources/bambu"
rng = random.Random(20261225)
cases = []


def case(name, *messages):
    cases.append({"name": name, "messages": [m if isinstance(m, str) else json.dumps(m, ensure_ascii=False) for m in messages]})


def p(**fields):
    return {"print": fields}


def ams(*units, **fields):
    return {"ams": [dict(u) for u in units], **fields}


def unit(id, *trays, **fields):
    return {"id": str(id), "tray": list(trays), **fields}


def tray(id, **fields):
    return {"id": str(id), **fields}


PLA = dict(tray_info_idx="GFA00", tray_type="PLA", tray_color="FFFFFFFF", remain=80, nozzle_temp_max="230", nozzle_temp_min="190")
BLANK = dict(tray_info_idx="", tray_type="", tray_color="00000000")


def sample(name):
    data = json.loads((SAMPLES / f"MOCK-{name}.json").read_text())
    return data["pushall"], data["get_version"]


def curated():
    case("格式错误和空消息", "{}", "not json", '{"print":null}', p(), {"info": {"module": []}}, {"system": {}}, p(mc_percent=1), "[]", '{"print":[]}', '{"print":5}')
    case("数字和文本混用", p(mc_percent="42", layer_num=3.0, total_layer_num="100", mc_remaining_time=12.9, gcode_state="RUNNING", nozzle_temper="220.5",
                      nozzle_target_temper=220, bed_temper=59.8, cooling_fan_speed="7", big_fan1_speed=3, big_fan2_speed="", hms=[{"attr": "50331904", "code": 65543}]),
         p(mc_percent=""), p(mc_percent=None), p(mc_percent=43.7), p(mc_percent="43.7"), p(mc_percent=True), p(layer_num="abc"), p(layer_num=99999999999),
         p(gcode_state=5), p(gcode_state=True), p(gcode_state={"a": 1}), p(nozzle_temper="x"), p(nozzle_temper=""), p(bed_temper=" 61 "),
         p(hms={"attr": 1}), p(lights_report=[{"node": "chamber_light", "mode": "on", "x": 1}]), p(MC_PERCENT=9), p(mc_percent=0))
    case("AMS 字段类型", p(ams=ams(unit(0, tray(0, state="3", **PLA), humidity=4, humidity_raw="35", temp=26.5, dry_time="0", info=1001), tray_now="0", tray_tar=1, power_on_flag="true", tray_exist_bits=1)),
         p(ams=ams(unit(0, temp="27.0", info="1001"), power_on_flag=0)), p(ams=ams(unit(0, humidity_raw="bad"))), p(ams=ams(unit(0, tray(0, remain="70")))),
         p(ams=ams(unit(0, humidity_raw=36), tray_exist_bits="zz")), p(ams=ams(unit(0), tray_exist_bits=" 0 ")), p(ams=ams(unit(0), power_on_flag="maybe")),
         p(ams=[]), p(ams={"ams": {}}), p(ams={"ams": None, "tray_now": 255}))
    case("一次打印", p(gcode_state="IDLE", mc_percent=0, layer_num=0), p(gcode_state="PREPARE"), p(gcode_state="RUNNING"), p(layer_num=1, total_layer_num=20, mc_remaining_time=60),
         *[p(mc_percent=n) for n in (5, 9, 10, 10, 11, 20, 30, 41, 50, 98, 99, 100)], p(gcode_state="PAUSE"), p(gcode_state="RUNNING"), p(gcode_state="FINISH"),
         p(gcode_state="FINISH"), p(gcode_state="PREPARE", mc_percent=0, layer_num=0), p(gcode_state="FAILED"), p(gcode_state="RUNNING"), p(gcode_state="FAILED"))
    case("准备阶段直接完成", p(gcode_state="PREPARE", layer_num=0), p(gcode_state="FINISH", mc_percent=100, layer_num=1), p(gcode_state="PAUSE"), p(gcode_state="FAILED"))
    case("P1S 无 RFID 耗材用在位图判断", p(ams=ams(unit(0, tray(0, **PLA), tray(1, **PLA)), tray_exist_bits="f")),
         p(ams=ams(unit(0, tray(1, **BLANK)), tray_exist_bits="f")), p(ams={"tray_exist_bits": "d"}), p(ams={"tray_exist_bits": "f"}),
         p(ams=ams(unit(0, tray(1, **PLA)))), p(ams={"tray_exist_bits": "0"}))
    case("只有编号的卸料消息", p(ams=ams(unit(0, tray(0, **PLA)))), p(ams=ams(unit(0, tray(0, k=0.02)))), p(ams=ams(unit(0, tray(0, k=None)))), p(ams=ams(unit(0, tray(0)))),
         p(ams=ams(unit(0, tray(0, tray_info_idx="GFG00", tray_type="PETG")))), p(ams=ams(unit(0, tray(0, state=None)))), p(ams=ams(unit(0, tray(0, tray_info_idx="")))))
    case("tray_exist_bits 每个 AMS 占 4 位", p(ams=ams(unit(0, *[tray(i) for i in range(4)]), unit(2, *[tray(i) for i in range(5)]), unit(128, tray(0)), unit(0, tray(0, remain=1)), tray_exist_bits="10eff")),
         p(ams={"tray_exist_bits": "ffffffffffffffffffffffffff"}), p(ams={"tray_exist_bits": "-1"}), p(ams={"tray_exist_bits": "+3"}), p(ams={"tray_exist_bits": ""}))
    case("state 的各种取值", p(ams=ams(unit(0, tray(0, state=11, **PLA)))), *[p(ams=ams(unit(0, tray(0, state=s)))) for s in (3, 1, 9, 27, 5, 283, 160, 11, 0, 3, 2, 11, -1)],
         p(ams=ams(unit(0, tray(0, tray_type="Empty")))), p(ams=ams(unit(0, tray(0, tray_type="PLA", state=10)))))
    case("版本信息分批到达", {"print": {"ams": ams(unit(35, tray(8, state=160))), "vir_slot": [tray(247, tray_type="TPU")]},
                      "info": {"module": [{"name": "ota", "product_name": "Bambu Lab H3C"}, {"name": "n10a/35"}]}},
         {"info": {"command": "get_version", "module": [{"name": "ap2", "hw_ver": "AP05"}]}}, {"info": {"module": [{"name": "ota", "sn": "x"}, {"name": None}, {"name": "ota", "id": 1}]}},
         {"info": {"module": [{"name": "n11a", "id": 36}]}}, p(ams=ams(unit(36, tray(1, state=27, **PLA)), unit(35, tray(8, state=27)))))
    case("料架虚拟槽", p(ams=ams(unit(32, tray(8, state=160), info="6")), vir_slot=[tray(247, state=27, **PLA)]), p(vir_slot=[tray(247, state=0)]),
         p(vir_slot=[tray(247, tray_type="PETG", tray_info_idx="GFG00")]), p(vir_slot=[tray(247)]), p(vir_slot=[tray(247, tray_type="ABS")]), p(vir_slot=[]), p(vir_slot=[tray(254), tray(255, **PLA)]))
    case("料架分区烘干", p(ams=ams(unit(0, tray(0, tray_type="ABS")), unit(32, tray(8, state=27, tray_type="PLA"), info="6", zone_info=[{"zone_id": 0, "dry_time": 20, "zone_slots": [1, 2]}]))),
         p(ams=ams({"id": "32", "zone_info": [{"zone_id": 0, "dry_time": 19}]})), p(ams=ams({"id": "32", "zone_info": [{"zone_id": 1, "temp": 20.5, "humidity_raw": "30", "dry_setting": {"dry_duration": "5"}}]})),
         p(ams=ams({"id": "32", "zone_info": [{"zone_id": 1, "dry_setting": {"dry_filament": "PLA"}}]})), p(ams=ams({"id": "0", "dry_setting": {"dry_temperature": 55}, "dry_time": 3})),
         p(ams=ams(unit(32, tray(8, state=5)))), p(ams=ams(unit(32, tray(8, state=160)))))
    case("双喷头", p(vir_slot=[tray(254), tray(255)], device={"extruder": {"state": 0x8002, "info": [{"id": 0, "snow": 0xFFFF, "temp": (220 << 16) | 215}, {"id": 1, "snow": 0x0102, "temp": 25}]}}),
         p(device={"extruder": {"state": 0x8012}}), p(device={"extruder": {"info": [{"id": 1, "snow": 0xFE00}]}}), p(device={"extruder": {"info": [{"id": 1, "snow": 0xFE01}]}}),
         p(device={"extruder": {"info": [{"id": 1, "snow": 0x8000, "temp": (255 << 16) | 30}]}}), p(device={"extruder": {"info": [{"snow": 1}, {"snow": 2}]}}), p(device={"extruder": {"state": 0x20}}))
    case("挤出机没有编号", p(ams={"tray_now": "6"}, device={"extruder": {"info": [{"snow": 3, "temp": 200}]}}), p(device={"extruder": {"info": [{"snow": 258}, {"snow": 4, "temp": 9}]}}),
         p(device={"extruder": {"state": 16}}), p(device={"extruder": {"info": []}}), p(device={"extruder": {"state": 48}}))
    case("当前槽位编号", *[p(ams=ams(unit(0, tray(1, **PLA)), unit(1, tray(2, **PLA)), unit(128, tray(0, **PLA)), tray_now=str(n)), vt_tray=tray(254, **PLA)) for n in (1, 6, 3, 15, 16, 128, 136, 137, 254, 255, 256, -1)])
    case("风扇", *[p(cooling_fan_speed=n, big_fan1_speed=str(15 - n), big_fan2_speed=n - 5) for n in range(17)],
         p(device={"airduct": {"parts": [{"id": 16, "state": 1}, {"id": 160, "state": 35}], "state": 2}}), p(device={"airduct": {"parts": [{"id": 16}, {"state": 40}, {"id": 48, "state": 3}]}}),
         p(device={"ctc": {"info": {"temp": (45 << 16) | 38}, "state": 1}}), p(device={"ctc": {"state": 2}}), p(device={"ctc": {"info": {"temp": 40}}}))
    case("湿度", *[p(ams=ams(unit(0, humidity_raw=n), unit(128, humidity_raw=40 - n))) for n in (15, 19, 20, 21, 25, 18, 30)], p(ams=ams(unit(1, humidity_raw=50))))
    case("网络和灯", p(net={"conf": 16, "info": [{"ip": 1677830336, "mask": 16777215}, {"ip": 0}]}), p(net={"conf": {"b": 1, "a": [2]}, "info": []}), p(net={"info": [{"ip": 0}]}), p(net={"info": [{"ip": 4261521600}]}),
         p(lights_report=[{"node": "chamber_light", "mode": "on"}, {"node": "work_light", "mode": "flashing"}]), p(lights_report=[{"node": "chamber_light", "mode": "off"}]), p(lights_report=[]),
         p(hms=[]), p(hms=[{"attr": 117444608, "code": 131073}]), p(hms=[{"attr": 117444608, "code": 131073}]), p(hms=[]))
    case("摄像头", p(ipcam={"current_liveview": 4, "support_liveview_cams": [5, 4, 4, 9], "rtsp_url": "rtsps://x"}), p(ipcam={"current_liveview": "5"}), p(ipcam={"current_liveview": 5, "support_liveview_cams": 1}),
         p(ipcam={"current_liveview": True}), p(ipcam={"support_liveview_cams": [4, "5", 5.0], "rtsp_url": "disable"}), p(ipcam={"ipcam_record": "enable"}))
    case("外挂料盘", p(vt_tray=tray(254, **PLA)), p(vt_tray={"id": "254", "tray_type": "PETG"}), p(vt_tray=tray(254)), p(vt_tray={"remain": 5}), p(vir_slot=[tray(255, **PLA)]), p(vir_slot=[]), p(vir_slot=[tray(254), tray(255)]))
    for name in ("H3C", "P3C"):
        full, version = sample(name)
        rack = full["print"]["ams"]["ams"][0]["id"]
        case(f"{name} 样本", full, version, p(ams=ams(unit(rack, tray(0, state=160)))), p(ams=ams(unit(rack, tray(0, state=27, **PLA)))),
             p(device={"extruder": {"info": [{"id": 0, "snow": int(rack) << 8 | 1}]}}), p(device={"extruder": {"info": [{"id": 0, "snow": 247 << 8}]}}), full, version)
        case(f"{name} 先收到版本信息", version, p(gcode_state="RUNNING"), full)


def maybe(probability):
    return rng.random() < probability


def loose(value):
    """同一个数字随机写成数字或文本。"""
    return str(value) if maybe(0.4) else value


def random_tray(id, profile):
    kind = rng.random()
    if kind < 0.12:
        return tray(id)
    result = tray(id)
    if profile != "legacy" and maybe(0.6):
        result["state"] = loose(rng.choice([0, 1, 3, 9, 11, 10, 27, 160, 283]))
    if kind < 0.3:
        return result
    if maybe(0.5):
        result["remain"] = loose(rng.choice([-1, 0, 50, 100]))
    if maybe(0.6):
        result["tray_info_idx"] = rng.choice(["", "GFA00", "GFG00", "P123"])
    if maybe(0.6):
        result["tray_type"] = rng.choice(["", "PLA", "PETG", "Empty", "ABS"])
    if maybe(0.4):
        result["tray_color"] = rng.choice(["FFFFFFFF", "000000FF", "00000000", ""])
    if maybe(0.3):
        result["nozzle_temp_max"], result["nozzle_temp_min"] = "230", 190
    if maybe(0.3):
        result["k"] = 0.02
    return result


def random_message(profile):
    fields = {}
    if maybe(0.3):
        fields["gcode_state"] = rng.choice(["IDLE", "PREPARE", "RUNNING", "RUNNING", "PAUSE", "FINISH", "FAILED"])
    if maybe(0.3):
        fields["mc_percent"] = loose(rng.choice([0, 9, 10, 15, 20, 50, 99, 100]))
    if maybe(0.3):
        fields["layer_num"] = loose(rng.randint(0, 2))
    if maybe(0.2):
        fields["nozzle_temper"], fields["bed_temper"] = 20 + rng.randint(0, 2000) / 10, rng.randint(200, 900) / 10
    if maybe(0.2):
        fields["cooling_fan_speed"] = str(rng.randint(0, 15))
    if maybe(0.1):
        fields["hms"] = rng.choice([[], [{"attr": 117444608, "code": 131073}]])
    slots, ids = (4, [0, 1, 128]) if profile != "rack" else (9, [0, 32])
    if maybe(0.6):
        units = []
        for id in rng.sample(ids, rng.randint(1, len(ids))):
            u = {"id": str(id)}
            if maybe(0.8):
                count = 1 if id == 128 else slots if id == 32 else 4
                u["tray"] = [random_tray(n, profile) for n in rng.sample(range(count), rng.randint(1, count))]
            if id == 32 and maybe(0.7):
                u["info"] = "240002006"
            if maybe(0.3):
                u["humidity_raw"] = loose(rng.randint(15, 25))
            if maybe(0.2):
                u["temp"] = str(rng.randint(200, 300) / 10)
            units.append(u)
        fields["ams"] = {"ams": units}
    if maybe(0.3):
        fields.setdefault("ams", {})["tray_exist_bits"] = f"{rng.randint(0, 255):x}"
    if maybe(0.3):
        fields.setdefault("ams", {})["tray_now"] = str(rng.choice([0, 1, 2, 5, 7, 128, 254, 255]))
    if profile == "legacy" and maybe(0.2):
        fields["vt_tray"] = random_tray(254, profile)
    if profile != "legacy" and maybe(0.3):
        choices = [254, 255] + ([247, 248, 253] if profile == "rack" else [])
        fields["vir_slot"] = [random_tray(n, profile) for n in rng.sample(choices, rng.randint(0, len(choices)))]
    if profile != "legacy" and maybe(0.3):
        snow = rng.choice([0, 1, 0x0102, 0x8000, 0xFE00, 0xFF00, 0xFFFF, 0xFF, 247 << 8, 32 << 8 | 8, 32 << 8 | 9])
        fields["device"] = {"extruder": {"state": rng.choice([0, 16]), "info": [{"id": rng.randint(0, 1), "snow": snow, "temp": rng.randint(20, 300)}]}}
    message = p(**fields)
    if profile == "rack" and maybe(0.15):
        message["info"] = {"module": rng.sample([{"name": "ota", "product_name": "Bambu Lab H3C"}, {"name": "n10a", "id": 32}, {"name": "ap2"}], rng.randint(1, 3))}
    return message


curated()
for number in range(150):
    kind = ("legacy", "dual", "rack")[number % 3]
    case(f"随机 {number} {kind}", *[random_message(kind) for _ in range(25)])
pathlib.Path(sys.argv[1]).write_text(json.dumps(cases, ensure_ascii=False))
print(len(cases), "组", sum(len(c["messages"]) for c in cases), "条消息")
