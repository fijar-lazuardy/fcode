import type { ColorValue } from "react-native";
import Svg, { Text as SvgText } from "react-native-svg";
import { withUniwind } from "uniwind";

const ThemedText = withUniwind(SvgText);

export function T3Wordmark(props: {
  readonly height: number;
  readonly color?: ColorValue;
  readonly colorClassName?: string;
}) {
  const aspectRatio = 94.3941 / 56.96;
  return (
    <Svg
      accessibilityLabel="fcode"
      height={props.height}
      width={props.height * aspectRatio}
      viewBox="15.5309 37 94.3941 56.96"
    >
      {/* Stands in until the fcode mark is drawn. */}
      <ThemedText
        x="62.73"
        y="77"
        textAnchor="middle"
        fontSize="36"
        fontWeight="bold"
        color={props.color}
        colorClassName={props.colorClassName}
        fill="currentColor"
      >
        fcode
      </ThemedText>
    </Svg>
  );
}
