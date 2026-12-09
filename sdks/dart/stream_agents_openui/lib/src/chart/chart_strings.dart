import 'package:flutter/foundation.dart';
import 'package:stream_agents_openui/src/chart/chart_semantics.dart';
// Here for the [ChartView] doc link below only; nothing in this file's code
// uses it.
import 'package:stream_agents_openui/src/chart/chart_view.dart';
import 'package:stream_agents_openui/src/chart/uspec.dart';

/// The text a chart shows or reads out: names for what the data left unnamed,
/// the legend's overflow entry and the screen-reader summary.
///
/// [ChartView] takes one as an argument; the default is [DefaultChartStrings],
/// in English.
@immutable
abstract class ChartStrings {
  /// Creates a [ChartStrings].
  const ChartStrings();

  /// The name to use for a chart series the data didn't name. Reaches the
  /// screen as a heatmap's row label, and is read out by
  /// [chartSemanticsLabel].
  String get unnamedChartSeries;

  /// The name to use for a pie slice, a radial chart's ring or a single
  /// stacked bar's part the data didn't name, given its 1-based [number] in
  /// the data. Shown in the chart's legend and read out by
  /// [chartSemanticsLabel].
  String unnamedChartSlice(int number);

  /// The last entry of a chart legend too long to list in full, standing for
  /// the [count] entries left out.
  String chartLegendMore(int count);

  /// The screen-reader summary of a chart.
  ///
  /// [ChartView] paints to a canvas, so this is the only thing a reader has to
  /// go on; [ChartSemantics] carries the facts, already formatted.
  ///
  /// One method rather than a dozen phrase-sized ones, because a sentence's
  /// word order varies far more between languages than a tooltip's. Switch on
  /// [ChartSemantics.kind] and drop any clause whose fact is absent, the way
  /// [DefaultChartStrings] does.
  String chartSemanticsLabel(ChartSemantics chart);
}

/// The English [ChartStrings].
class DefaultChartStrings extends ChartStrings {
  /// Creates a [DefaultChartStrings].
  const DefaultChartStrings();

  @override
  String get unnamedChartSeries => 'Series';

  @override
  String unnamedChartSlice(int number) => 'Slice $number';

  @override
  String chartLegendMore(int count) => '+$count more';

  @override
  String chartSemanticsLabel(ChartSemantics chart) {
    final parts = <String>[
      switch (chart.kind) {
        USpecKind.line => 'Line chart',
        USpecKind.area => 'Area chart',
        USpecKind.bar => 'Bar chart',
        USpecKind.pie => 'Pie chart',
        USpecKind.scatter => 'Scatter chart',
        USpecKind.bubble => 'Bubble chart',
        USpecKind.heatmap => 'Heatmap',
        USpecKind.histogram => 'Histogram',
        USpecKind.horizontalBar => 'Horizontal bar chart',
        USpecKind.radar => 'Radar chart',
        USpecKind.radial => 'Radial chart',
        USpecKind.singleStackedBar => 'Single stacked bar chart',
      },
      if (chart.title case final title?) title,
    ];

    if (chart.isEmpty) return [...parts, 'no data'].join(', ');

    // A pie, a radial chart and a single stacked bar draw one series and no
    // axes. A histogram draws one series too, and its x axis is the buckets it
    // derived rather than anything the data named. A radar's spokes are its
    // categories.
    final (hasAxes, hasSeries) = switch (chart.kind) {
      USpecKind.pie || USpecKind.histogram || USpecKind.radial || USpecKind.singleStackedBar => (false, false),
      USpecKind.radar => (false, true),
      USpecKind.line ||
      USpecKind.bar ||
      USpecKind.area ||
      USpecKind.scatter ||
      USpecKind.bubble ||
      USpecKind.heatmap ||
      USpecKind.horizontalBar => (true, true),
    };
    if (hasAxes) {
      if (chart.xLabel case final label?) parts.add('$label on the x axis');
      if (chart.yLabel case final label?) parts.add('$label on the y axis');
    }
    if (hasSeries) {
      // Skipped for one series, whose name almost always repeats the title or
      // the y label, and for a heatmap, whose series *are* its rows and are
      // named as such below.
      if (chart.seriesNames.length > 1 && chart.kind != USpecKind.heatmap) {
        parts.add('${chart.seriesNames.length} series: ${_names(chart.seriesNames)}');
      }
    }

    switch (chart.kind) {
      case USpecKind.pie:
        // The slices' names are drawn outside the semantics tree, so a reader
        // only hears them here. An empty pie said "no data" above.
        parts.add('${_count(chart.sliceLabels.length, 'slice')}: ${_names(chart.sliceLabels)}');
        if (chart.largestSliceLabel case final label? when chart.largestSlicePercent != null) {
          parts.add('largest $label at ${chart.largestSlicePercent} percent');
        }
      case USpecKind.bar || USpecKind.horizontalBar || USpecKind.radar:
        parts
          ..add(_count(chart.categoryCount, 'category', plural: 'categories'))
          ..add(_range(chart));
      case USpecKind.radial:
        // The rings' names are drawn outside the semantics tree too.
        parts
          ..add('${_count(chart.sliceLabels.length, 'ring')}: ${_names(chart.sliceLabels)}')
          ..add(_range(chart));
      case USpecKind.singleStackedBar:
        parts.add('${_count(chart.sliceLabels.length, 'part')}: ${_names(chart.sliceLabels)}');
        if (chart.largestSliceLabel case final label? when chart.largestSlicePercent != null) {
          parts.add('largest $label at ${chart.largestSlicePercent} percent');
        }
      case USpecKind.histogram:
        parts
          ..add(_count(chart.pointCount, 'sample'))
          ..add(_range(chart));
      case USpecKind.heatmap:
        // A heatmap rarely names its axes, and the painted row and column
        // labels are excluded from the tree — so naming them here is the only
        // way a reader learns the rows are Mon and Tue, not just that there
        // are two.
        parts
          ..add('${_count(chart.rowCount, 'row')} by ${_count(chart.columnCount, 'column')}')
          ..add('rows: ${chart.seriesNames.join(', ')}')
          ..add('columns: ${chart.columnLabels.join(', ')}')
          ..add(_range(chart));
      case USpecKind.line || USpecKind.area || USpecKind.scatter || USpecKind.bubble:
        parts
          ..add(_count(chart.pointCount, 'point'))
          ..add(_range(chart));
        // Null for everything but a bubble — see [ChartSemantics.sizeMin].
        if (chart.sizeMin case final min?) parts.add('sizes $min to ${chart.sizeMax}');
    }

    return parts.join(', ');
  }

  /// [names] joined into a list, cut off after eight so a long legend doesn't
  /// become a minute of speech: `'A, B, C'`, `'A, …, H, and 4 more'`.
  static String _names(List<String> names) {
    const max = 8;
    if (names.length <= max) return names.join(', ');
    return '${names.take(max).join(', ')}, and ${names.length - max} more';
  }

  static String _range(ChartSemantics chart) => 'values ${chart.valueMin} to ${chart.valueMax}';

  /// `'1 row'`, `'4 columns'`. English pluralization, which a translation replaces
  /// along with the rest of the sentence.
  static String _count(int count, String singular, {String? plural}) =>
      '$count ${count == 1 ? singular : plural ?? '${singular}s'}';
}
