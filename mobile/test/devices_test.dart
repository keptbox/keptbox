import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/screens/sections.dart' show deviceName;

void main() {
  test('devices are named as people call them', () {
    expect(deviceName('KeptBox Android (Xiaomi 21081111RG; Android 11)'), 'Xiaomi 21081111RG · Android 11');
    expect(deviceName('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36'), 'Chrome on Windows');
    expect(deviceName('Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36'), 'Chrome on Android');
    expect(deviceName('Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0'), 'Firefox on Linux');
    expect(deviceName('Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/140.0 Safari/537.36 Edg/140.0'), 'Edge on Windows');
    expect(deviceName(''), 'Unknown device');
    expect(deviceName('rclone/v1.70'), 'rclone/v1.70');
  });
}
