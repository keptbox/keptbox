import 'dart:async';
import 'dart:isolate';

/// Reading and writing thousands of rows is not for the thread that draws. A short text ([size] in bytes) is quicker done
/// here than sent. [work] must hold nothing but plain
/// values, as what it holds goes along: make it in a static function, or it may hold the whole object it was made in.
Future<R> aside<R>(int size, R Function() work) => size < 100000 ? Future.sync(work) : Isolate.run(work);
