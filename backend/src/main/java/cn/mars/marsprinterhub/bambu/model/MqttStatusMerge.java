package cn.mars.marsprinterhub.bambu.model;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.function.BinaryOperator;
import java.util.function.Function;

public final class MqttStatusMerge {

    private MqttStatusMerge() {
    }

    public static <T, K> List<T> byId(List<T> previous, List<T> update, Function<T, K> id,
                                     BinaryOperator<T> merge) {
        if (update == null) {
            return previous;
        }
        Map<K, T> entries = new LinkedHashMap<>();
        add(entries, previous, id, merge);
        add(entries, update, id, merge);
        return new ArrayList<>(entries.values());
    }

    private static <T, K> void add(Map<K, T> entries, List<T> list, Function<T, K> id,
                                   BinaryOperator<T> merge) {
        if (list == null) {
            return;
        }
        for (T item : list) {
            K key = item == null ? null : id.apply(item);
            if (key != null) {
                entries.merge(key, item, merge);
            }
        }
    }
}
