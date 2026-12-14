import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/screens/photos.dart';

void main() {
  test('the rail marks each year where it starts', () {
    // A month heading, then rows: 2025 takes the first half, 2024 the second.
    final heights = [10.0, 40.0, 10.0, 40.0, 10.0, 90.0];
    final months = [DateTime(2025, 9), null, DateTime(2025, 1), null, DateTime(2024, 12), null];
    expect(railMarks(heights, months), [(0.0, '2025'), (.5, '2024')]);
  });

  test('within one year it marks months instead', () {
    final marks = railMarks([10, 40, 10, 40], [DateTime(2025, 9), null, DateTime(2025, 8), null], monthName: (m) => 'm${m.month}');
    expect(marks, [(0.0, 'm9'), (.5, 'm8')]);
  });

  test('nothing to mark in an empty list', () => expect(railMarks([], []), isEmpty));
}
