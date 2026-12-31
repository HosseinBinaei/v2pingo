package com.v2pingo.app.ui

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.v2pingo.app.R

// Vazirmatn is bundled for its Persian (and Latin) glyphs: the system Naskh
// fallback looks dated next to the rest of the interface.
val Vazirmatn = FontFamily(
    Font(R.font.vazirmatn_regular, FontWeight.Normal),
    Font(R.font.vazirmatn_medium, FontWeight.Medium),
    Font(R.font.vazirmatn_semibold, FontWeight.SemiBold),
    Font(R.font.vazirmatn_bold, FontWeight.Bold),
)

private fun appStyle(size: Int, line: Int, weight: FontWeight, spacing: Double = 0.0) = TextStyle(
    fontFamily = Vazirmatn,
    fontWeight = weight,
    fontSize = size.sp,
    lineHeight = line.sp,
    letterSpacing = spacing.sp,
    // Tabular figures keep counters and latencies from shifting while they tick.
    fontFeatureSettings = "tnum",
)

private val AppTypography = Typography(
    displayLarge = appStyle(42, 50, FontWeight.Bold, -0.5),
    displayMedium = appStyle(34, 42, FontWeight.Bold, -0.25),
    displaySmall = appStyle(28, 36, FontWeight.Bold),
    headlineLarge = appStyle(26, 34, FontWeight.Bold, -0.2),
    headlineMedium = appStyle(22, 30, FontWeight.Bold, -0.1),
    headlineSmall = appStyle(20, 28, FontWeight.SemiBold),
    titleLarge = appStyle(18, 26, FontWeight.SemiBold),
    titleMedium = appStyle(15, 22, FontWeight.SemiBold),
    titleSmall = appStyle(14, 20, FontWeight.SemiBold),
    bodyLarge = appStyle(15, 25, FontWeight.Normal),
    bodyMedium = appStyle(14, 22, FontWeight.Normal),
    bodySmall = appStyle(12, 18, FontWeight.Normal),
    labelLarge = appStyle(13, 18, FontWeight.Medium),
    labelMedium = appStyle(12, 16, FontWeight.Medium),
    labelSmall = appStyle(11, 14, FontWeight.Medium, 0.2),
)

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(10.dp),
    medium = RoundedCornerShape(14.dp),
    large = RoundedCornerShape(20.dp),
    extraLarge = RoundedCornerShape(26.dp),
)

// AppColors carries the brand tokens Material 3 has no slot for: the coral
// signal accent (live state and the mark's dot) and the progress track.
@Immutable
data class AppColors(
    val accent: Color,
    val onAccent: Color,
    val accentSoft: Color,
    val onAccentSoft: Color,
    val success: Color,
    val successSoft: Color,
    val onSuccessSoft: Color,
    val warning: Color,
    val warningSoft: Color,
    val onWarningSoft: Color,
    val hairline: Color,
    val outlineStrong: Color,
    val track: Color,
)

// The product ships a single light theme: a calm porcelain surface, pine for
// actions and structure, and coral as the one live-signal accent.
private val LightAppColors = AppColors(
    accent = Color(0xFFC2411B),
    onAccent = Color(0xFFFFFFFF),
    accentSoft = Color(0xFFFBE6DD),
    onAccentSoft = Color(0xFF8F2C0B),
    success = Color(0xFF0E5248),
    successSoft = Color(0xFFDCEBE4),
    onSuccessSoft = Color(0xFF0C463D),
    warning = Color(0xFF8A5A00),
    warningSoft = Color(0xFFF7E8C8),
    onWarningSoft = Color(0xFF6B4500),
    hairline = Color(0xFFE3E8E2),
    outlineStrong = Color(0xFF7A8882),
    track = Color(0xFFE6EBE5),
)

val LocalAppColors = staticCompositionLocalOf { LightAppColors }

val appColors: AppColors
    @Composable
    @ReadOnlyComposable
    get() = LocalAppColors.current

private val LightColors = lightColorScheme(
    primary = Color(0xFF0E5248),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFDCEBE4),
    onPrimaryContainer = Color(0xFF0C463D),
    secondary = Color(0xFF44584F),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFE7EEE9),
    onSecondaryContainer = Color(0xFF1B2B26),
    tertiary = Color(0xFFC2411B),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFFBE6DD),
    onTertiaryContainer = Color(0xFF8F2C0B),
    background = Color(0xFFF5F6F2),
    onBackground = Color(0xFF111917),
    surface = Color(0xFFFFFFFF),
    onSurface = Color(0xFF111917),
    surfaceVariant = Color(0xFFEDF1EC),
    onSurfaceVariant = Color(0xFF56645F),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFFAFBF8),
    surfaceContainer = Color(0xFFF2F4EF),
    surfaceContainerHigh = Color(0xFFEDF0EB),
    surfaceContainerHighest = Color(0xFFE8ECE6),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    outline = Color(0xFF7A8882),
    outlineVariant = Color(0xFFE3E8E2),
    scrim = Color(0xFF000000),
)

@Composable
fun V2PingoTheme(content: @Composable () -> Unit) {
    CompositionLocalProvider(LocalAppColors provides LightAppColors) {
        MaterialTheme(
            colorScheme = LightColors,
            typography = AppTypography,
            shapes = AppShapes,
            content = content,
        )
    }
}
