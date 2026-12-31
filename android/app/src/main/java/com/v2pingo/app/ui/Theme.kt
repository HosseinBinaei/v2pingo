package com.v2pingo.app.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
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
    displayLarge = appStyle(44, 52, FontWeight.Bold, -0.5),
    displayMedium = appStyle(36, 44, FontWeight.Bold, -0.25),
    displaySmall = appStyle(30, 38, FontWeight.Bold),
    headlineLarge = appStyle(28, 36, FontWeight.Bold, -0.25),
    headlineMedium = appStyle(24, 32, FontWeight.Bold, -0.15),
    headlineSmall = appStyle(21, 29, FontWeight.SemiBold),
    titleLarge = appStyle(19, 27, FontWeight.SemiBold),
    titleMedium = appStyle(16, 24, FontWeight.SemiBold),
    titleSmall = appStyle(14, 22, FontWeight.SemiBold),
    bodyLarge = appStyle(16, 26, FontWeight.Normal),
    bodyMedium = appStyle(14, 23, FontWeight.Normal),
    bodySmall = appStyle(13, 20, FontWeight.Normal),
    labelLarge = appStyle(14, 20, FontWeight.Medium),
    labelMedium = appStyle(12, 16, FontWeight.Medium),
    labelSmall = appStyle(11, 15, FontWeight.Medium, 0.2),
)

private val AppShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(12.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
    extraLarge = RoundedCornerShape(28.dp),
)

// AppColors carries the two brand colors Material 3 has no slot for: the coral
// signal accent (primary action and live state) and the pine instrument panel.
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
    val heroCard: Color,
    val onHeroCard: Color,
    val onHeroCardMuted: Color,
)

private val LightAppColors = AppColors(
    accent = Color(0xFFC2411B),
    onAccent = Color(0xFFFFFFFF),
    accentSoft = Color(0xFFFBE3D9),
    onAccentSoft = Color(0xFF8F2C0B),
    success = Color(0xFF0E5C4C),
    successSoft = Color(0xFFD6E8DF),
    onSuccessSoft = Color(0xFF0E4F45),
    warning = Color(0xFF8A5A00),
    warningSoft = Color(0xFFF7E8C8),
    onWarningSoft = Color(0xFF6B4500),
    hairline = Color(0xFFE2E6DD),
    outlineStrong = Color(0xFF6F7F77),
    heroCard = Color(0xFF0E4F45),
    onHeroCard = Color(0xFFFFFFFF),
    onHeroCardMuted = Color(0xFFB9D8D0),
)

private val DarkAppColors = AppColors(
    accent = Color(0xFFFF8A65),
    onAccent = Color(0xFF2B0D05),
    accentSoft = Color(0xFF3D241B),
    onAccentSoft = Color(0xFFFFD9CC),
    success = Color(0xFF8AD5C4),
    successSoft = Color(0xFF143B33),
    onSuccessSoft = Color(0xFFB9E9DD),
    warning = Color(0xFFF0C36A),
    warningSoft = Color(0xFF3A2E12),
    onWarningSoft = Color(0xFFF6E1B0),
    hairline = Color(0xFF24302C),
    outlineStrong = Color(0xFF6B7C75),
    heroCard = Color(0xFF143B33),
    onHeroCard = Color(0xFFE7ECE8),
    onHeroCardMuted = Color(0xFFA9CFC5),
)

val LocalAppColors = staticCompositionLocalOf { LightAppColors }

val appColors: AppColors
    @Composable
    @ReadOnlyComposable
    get() = LocalAppColors.current

private val LightColors = lightColorScheme(
    primary = Color(0xFF0E4F45),
    onPrimary = Color(0xFFFFFFFF),
    primaryContainer = Color(0xFFD6E8DF),
    onPrimaryContainer = Color(0xFF0E4F45),
    secondary = Color(0xFF3F5C55),
    onSecondary = Color(0xFFFFFFFF),
    secondaryContainer = Color(0xFFDCE9E3),
    onSecondaryContainer = Color(0xFF17332D),
    tertiary = Color(0xFFC2411B),
    onTertiary = Color(0xFFFFFFFF),
    tertiaryContainer = Color(0xFFFBE3D9),
    onTertiaryContainer = Color(0xFF8F2C0B),
    background = Color(0xFFF3F4EE),
    onBackground = Color(0xFF0E1A17),
    surface = Color(0xFFFCFCF8),
    onSurface = Color(0xFF0E1A17),
    surfaceVariant = Color(0xFFE8EBE2),
    onSurfaceVariant = Color(0xFF4B5A55),
    surfaceContainerLowest = Color(0xFFFFFFFF),
    surfaceContainerLow = Color(0xFFF8F9F4),
    surfaceContainer = Color(0xFFF0F2EB),
    surfaceContainerHigh = Color(0xFFEAEDE4),
    surfaceContainerHighest = Color(0xFFE4E8DE),
    error = Color(0xFFB3261E),
    onError = Color(0xFFFFFFFF),
    errorContainer = Color(0xFFF9DEDC),
    onErrorContainer = Color(0xFF410E0B),
    outline = Color(0xFF8C9A92),
    outlineVariant = Color(0xFFCBD3C9),
    scrim = Color(0xFF000000),
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFF8AD5C4),
    onPrimary = Color(0xFF04231E),
    primaryContainer = Color(0xFF143B33),
    onPrimaryContainer = Color(0xFFB9E9DD),
    secondary = Color(0xFFB3CCC5),
    onSecondary = Color(0xFF1E3732),
    secondaryContainer = Color(0xFF2A433D),
    onSecondaryContainer = Color(0xFFCFE8E1),
    tertiary = Color(0xFFFF8A65),
    onTertiary = Color(0xFF2B0D05),
    tertiaryContainer = Color(0xFF3D241B),
    onTertiaryContainer = Color(0xFFFFD9CC),
    background = Color(0xFF0C1311),
    onBackground = Color(0xFFE7ECE8),
    surface = Color(0xFF131D1A),
    onSurface = Color(0xFFE7ECE8),
    surfaceVariant = Color(0xFF1B2723),
    onSurfaceVariant = Color(0xFFA6B3AD),
    surfaceContainerLowest = Color(0xFF0A100E),
    surfaceContainerLow = Color(0xFF101917),
    surfaceContainer = Color(0xFF16211E),
    surfaceContainerHigh = Color(0xFF1B2723),
    surfaceContainerHighest = Color(0xFF22302B),
    error = Color(0xFFF2B8B5),
    onError = Color(0xFF601410),
    errorContainer = Color(0xFF5C1A16),
    onErrorContainer = Color(0xFFFFDAD6),
    outline = Color(0xFF6B7C75),
    outlineVariant = Color(0xFF2C3A35),
    scrim = Color(0xFF000000),
)

@Composable
fun V2PingoTheme(content: @Composable () -> Unit) {
    val dark = isSystemInDarkTheme()
    CompositionLocalProvider(LocalAppColors provides if (dark) DarkAppColors else LightAppColors) {
        MaterialTheme(
            colorScheme = if (dark) DarkColors else LightColors,
            typography = AppTypography,
            shapes = AppShapes,
            content = content,
        )
    }
}
